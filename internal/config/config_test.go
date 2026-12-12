package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/kushal1o1/bunker/internal/pathexp"
)

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadAppliesDefaults(t *testing.T) {
	path := writeTemp(t, "bunker.yaml", `
servers:
  vps-01:
    host: 203.0.113.10
    backup:
      postgres:
        dbs: [project1_db]
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Concurrency != DefaultConcurrency {
		t.Errorf("concurrency = %d, want %d", cfg.Concurrency, DefaultConcurrency)
	}
	if cfg.Storage.S3 != nil {
		t.Errorf("storage.s3 = %+v, want nil by default", cfg.Storage.S3)
	}
	// The default is "~/<x>", so it must arrive fully expanded and absolute --
	// never the literal "~/<x>", which would resolve relative to the CWD.
	wantDir := filepath.Join(pathexp.Home(), "backups")
	if cfg.Storage.Dir != wantDir {
		t.Errorf("storage dir = %q, want %q", cfg.Storage.Dir, wantDir)
	}
	if !filepath.IsAbs(cfg.Storage.Dir) {
		t.Errorf("storage dir %q is not absolute", cfg.Storage.Dir)
	}
	if cfg.Retention.Daily != DefaultRetentionD || cfg.Retention.Weekly != DefaultRetentionW || cfg.Retention.Monthly != DefaultRetentionM {
		t.Errorf("retention defaults not applied: %+v", cfg.Retention)
	}
	s := cfg.Servers["vps-01"]
	if s.SSH.User != DefaultSSHUser {
		t.Errorf("ssh user = %q, want %q", s.SSH.User, DefaultSSHUser)
	}
	if s.SSH.Port != DefaultPort {
		t.Errorf("ssh port = %d, want %d", s.SSH.Port, DefaultPort)
	}
}

func TestLoadMissingHost(t *testing.T) {
	path := writeTemp(t, "bunker.yaml", `
servers:
  vps-01:
    backup:
      paths: [/srv/project1/media]
`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing host, got nil")
	}
	if !strings.Contains(err.Error(), "host is required") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestLoadNoBackupTarget(t *testing.T) {
	path := writeTemp(t, "bunker.yaml", `
servers:
  vps-01:
    host: 203.0.113.10
`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty backup spec, got nil")
	}
	if !strings.Contains(err.Error(), "postgres db or file path") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestLoadUnknownField(t *testing.T) {
	path := writeTemp(t, "bunker.yaml", `
servers:
  vps-01:
    host: 203.0.113.10
    backup:
      paths: [/srv/project1/media]
concurrenc: 5
`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for unknown field, got nil")
	}
}

func TestLoadEmptyServers(t *testing.T) {
	path := writeTemp(t, "bunker.yaml", `{}`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty servers, got nil")
	}
}

func TestServerNamesSorted(t *testing.T) {
	path := writeTemp(t, "bunker.yaml", `
servers:
  zebra:
    host: 203.0.113.1
    backup:
      paths: [/m]
  alpha:
    host: 203.0.113.2
    backup:
      paths: [/m]
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	names := cfg.ServerNames()
	if len(names) != 2 || names[0] != "alpha" || names[1] != "zebra" {
		t.Errorf("ServerNames = %v, want [alpha zebra]", names)
	}
}

// A tilde in storage.dir must be expanded at load time. Left as a literal
// string it becomes a path relative to the working directory, so snapshots
// are written to "./~/..." and the dry-run banner prints a location that is
// not where the data goes.
func TestStorageDirTildeIsExpandedNotRelative(t *testing.T) {
	path := writeTemp(t, "bunker.yaml", `
servers:
  vps-01:
    host: 203.0.113.1
    backup:
      paths: [/srv/data]
storage:
  dir: ~/backupsfromserver
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	want := filepath.Join(pathexp.Home(), "backupsfromserver")
	if cfg.Storage.Dir != want {
		t.Errorf("storage.dir = %q, want %q", cfg.Storage.Dir, want)
	}
	if strings.Contains(cfg.Storage.Dir, "~") {
		t.Errorf("storage.dir still contains a tilde: %q", cfg.Storage.Dir)
	}
	if !filepath.IsAbs(cfg.Storage.Dir) {
		t.Errorf("storage.dir %q is not absolute", cfg.Storage.Dir)
	}
}

// An already-relative dir is resolved against the working directory, so the
// printed path is honest about where snapshots will actually land.
func TestStorageDirRelativeBecomesAbsolute(t *testing.T) {
	path := writeTemp(t, "bunker.yaml", `
servers:
  vps-01:
    host: 203.0.113.1
    backup:
      paths: [/srv/data]
storage:
  dir: ./out/backups
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !filepath.IsAbs(cfg.Storage.Dir) {
		t.Errorf("storage.dir %q is not absolute", cfg.Storage.Dir)
	}
	if filepath.Base(cfg.Storage.Dir) != "backups" {
		t.Errorf("storage.dir = %q, want it to end in backups", cfg.Storage.Dir)
	}
}

func TestConnectTimeout(t *testing.T) {
	cases := []struct {
		name    string
		line    string // under ssh:, empty for none
		want    time.Duration
		wantErr string
	}{
		{name: "default", want: DefaultSSHTimeout},
		{name: "custom", line: "connect_timeout: 5s", want: 5 * time.Second},
		{name: "minutes", line: "connect_timeout: 1m", want: time.Minute},
		{name: "bare number", line: "connect_timeout: 10", wantErr: "cannot unmarshal !!int `10` into time.Duration"},
		{name: "too small", line: "connect_timeout: 500ms", wantErr: "at least 1s"},
		{name: "not a duration", line: "connect_timeout: soon", wantErr: "parse config"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTemp(t, "bunker.yaml", `
servers:
  vps-01:
    host: 203.0.113.10
    ssh:
      user: bunker
      `+tc.line+`
    backup:
      paths: [/srv/data]
`)
			cfg, err := Load(path)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Servers["vps-01"].SSH.ConnectTimeout; got != tc.want {
				t.Errorf("connect_timeout = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestKeepAliveInterval(t *testing.T) {
	cases := []struct {
		name    string
		line    string // under ssh:, empty for none
		want    time.Duration
		wantErr string
	}{
		{name: "default", want: DefaultKeepAlive},
		{name: "custom", line: "keepalive_interval: 30s", want: 30 * time.Second},
		{name: "too small", line: "keepalive_interval: 200ms", wantErr: "at least 1s"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTemp(t, "bunker.yaml", `
servers:
  vps-01:
    host: 203.0.113.10
    ssh:
      user: bunker
      `+tc.line+`
    backup:
      paths: [/srv/data]
`)
			cfg, err := Load(path)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Servers["vps-01"].SSH.KeepAliveInterval; got != tc.want {
				t.Errorf("keepalive_interval = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestStorageLocations(t *testing.T) {
	const s3Block = `
  s3:
    endpoint: https://s3.eu-central-1.amazonaws.com/
    bucket: my-bunker
    prefix: /prod`
	cases := []struct {
		name      string
		storage   string // body under storage:, empty for no storage block
		wantLocal bool
		wantS3    bool
		wantErr   string
	}{
		{name: "no storage block is local", wantLocal: true},
		{name: "dir only", storage: "\n  dir: ./b", wantLocal: true},
		{name: "s3 only", storage: s3Block, wantS3: true},
		{name: "both", storage: "\n  dir: ./b" + s3Block, wantLocal: true, wantS3: true},
		{name: "type is gone", storage: "\n  type: local", wantErr: "field type not found"},
		{name: "no scheme", storage: "\n  s3:\n    endpoint: s3.amazonaws.com\n    bucket: b", wantErr: "https:// or http://"},
		{name: "path in endpoint", storage: "\n  s3:\n    endpoint: https://s3.amazonaws.com/my-bunker\n    bucket: b", wantErr: "must not contain a path"},
		{name: "no bucket", storage: "\n  s3:\n    endpoint: https://s3.amazonaws.com", wantErr: "bucket is required"},
		{name: "no endpoint", storage: "\n  s3:\n    bucket: b", wantErr: "endpoint is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := `
servers:
  vps-01:
    host: 203.0.113.10
    backup:
      paths: [/srv/data]
`
			if tc.storage != "" {
				body += "storage:" + tc.storage + "\n"
			}
			cfg, err := Load(writeTemp(t, "bunker.yaml", body))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Storage.Dir != ""; got != tc.wantLocal {
				t.Errorf("local = %v (dir %q), want %v", got, cfg.Storage.Dir, tc.wantLocal)
			}
			if got := cfg.Storage.S3 != nil; got != tc.wantS3 {
				t.Fatalf("s3 = %v, want %v", got, tc.wantS3)
			}
			if tc.wantS3 {
				s3 := cfg.Storage.S3
				if s3.Endpoint != "https://s3.eu-central-1.amazonaws.com" {
					t.Errorf("endpoint = %q, want the trailing slash trimmed", s3.Endpoint)
				}
				if s3.Prefix != "prod/" {
					t.Errorf("prefix = %q, want \"prod/\"", s3.Prefix)
				}
			}
		})
	}
}

func TestEncryptionRecipient(t *testing.T) {
	const pub = "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"
	base := `
servers:
  vps-01:
    host: 203.0.113.10
    backup:
      paths: [/srv/project1/media]
encryption:
`
	cfg, err := Load(writeTemp(t, "bunker.yaml", base+"  recipient: \"  "+pub+"  \"\n"))
	if err != nil {
		t.Fatalf("valid recipient: %v", err)
	}
	if cfg.Encryption.Recipient != pub {
		t.Errorf("recipient = %q, want it trimmed to %q", cfg.Encryption.Recipient, pub)
	}
	if cfg.Encryption.Identity != DefaultIdentity {
		t.Errorf("identity = %q, want default %q", cfg.Encryption.Identity, DefaultIdentity)
	}

	for _, bad := range []string{"age1nope", "AGE-SECRET-KEY-1QQQ", "ssh-ed25519 AAAA"} {
		_, err := Load(writeTemp(t, "bunker.yaml", base+"  recipient: \""+bad+"\"\n"))
		if err == nil || !strings.Contains(err.Error(), "encryption.recipient") {
			t.Errorf("recipient %q: err = %v, want an encryption.recipient error", bad, err)
		}
	}

	// A private key pasted by mistake must not be printed back: the error
	// reaches logs and config check output.
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	_, err = Load(writeTemp(t, "bunker.yaml", base+"  recipient: "+id.String()+"\n"))
	if err == nil || !strings.Contains(err.Error(), "private key") {
		t.Fatalf("private key as recipient: err = %v, want it called a private key", err)
	}
	if strings.Contains(err.Error(), id.String()[15:40]) {
		t.Errorf("the error repeats the private key: %v", err)
	}
}

func TestAgentServers(t *testing.T) {
	base := `
servers:
  db-02:
    host: 203.0.113.20
    backup:
      paths: [/srv/data]
  web-01:
    agent: true
%s`
	s3 := "storage:\n  s3: {endpoint: https://s3.example.com, bucket: b}\n"

	cfg, err := Load(writeTemp(t, "bunker.yaml", fmt.Sprintf(base, s3)))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.PullServers(), ","); got != "db-02" {
		t.Errorf("PullServers = %s, want db-02", got)
	}
	if w := cfg.Servers["web-01"]; w.SSH.Port != 0 || w.SSH.User != "" {
		t.Errorf("ssh defaults applied to an agent server: %+v", w.SSH)
	}

	if _, err := Load(writeTemp(t, "bunker.yaml", fmt.Sprintf(base, ""))); err == nil || !strings.Contains(err.Error(), "set storage.s3") {
		t.Errorf("agent without s3: err = %v", err)
	}
	withHost := strings.Replace(base, "    agent: true\n", "    agent: true\n    host: 203.0.113.10\n", 1)
	if _, err := Load(writeTemp(t, "bunker.yaml", fmt.Sprintf(withHost, s3))); err == nil || !strings.Contains(err.Error(), "takes no host") {
		t.Errorf("agent with host: err = %v", err)
	}
}

// bunker.yaml checks its targets with the same rules as agent.yaml.
// Regression test: all of these used to load, and failed only on the
// server or not at all.
func TestLoadRejectsBadTargets(t *testing.T) {
	const valid = `
servers:
  web:
    host: 203.0.113.10
    backup:
      postgres:
        dbs: [shop]
      paths: [/srv/shop/uploads]
`
	cases := []struct{ name, from, to, want string }{
		{"no dbs", "dbs: [shop]", "dbs: []", "dbs is required"},
		{"db with slash", "dbs: [shop]", "dbs: [a/../../x]", "invalid database name"},
		{"db twice", "dbs: [shop]", "dbs: [shop, shop]", "listed twice"},
		{"bad port", "dbs: [shop]", "dbs: [shop]\n        port: 99999", "port out of range"},
		{"relative path", "[/srv/shop/uploads]", "[srv/shop]", "absolute path"},
		{"root path", "[/srv/shop/uploads]", "[/]", "refusing to archive /"},
		{"path twice", "[/srv/shop/uploads]", "[/srv/shop/uploads, /srv/shop/uploads/]", "listed twice"},
		{"bad server name", "  web:", "  ../evil:", "plain name"},
		{"negative retention", "servers:", "retention:\n  daily: -5\nservers:", "0 or more"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(valid, tc.from) {
				t.Fatalf("test setup: %q not in config", tc.from)
			}
			_, err := Load(writeTemp(t, "bunker.yaml", strings.Replace(valid, tc.from, tc.to, 1)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
	if _, err := Load(writeTemp(t, "bunker.yaml", valid)); err != nil {
		t.Fatalf("valid config: %v", err)
	}
}

// A trailing slash used to reach the server as "tar -C /srv/data data/",
// which fails there. Paths are archived cleaned.
func TestLoadCleansPaths(t *testing.T) {
	cfg, err := Load(writeTemp(t, "bunker.yaml", `
servers:
  web:
    host: 203.0.113.10
    backup:
      paths: [/srv/data/, /srv//logs]
`))
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.Servers["web"].Backup.Paths
	if len(got) != 2 || got[0] != "/srv/data" || got[1] != "/srv/logs" {
		t.Errorf("paths = %q, want [/srv/data /srv/logs]", got)
	}
}
