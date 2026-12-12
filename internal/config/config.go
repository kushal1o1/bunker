package config

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kushal1o1/bunker/internal/agekey"
	"github.com/kushal1o1/bunker/internal/model"
	"github.com/kushal1o1/bunker/internal/pathexp"
	"gopkg.in/yaml.v3"
)

const (
	DefaultConfigPath  = "bunker.yaml"
	DefaultConcurrency = 3
	DefaultPort        = 22
	DefaultSSHUser     = "root"
	DefaultSSHKey      = "~/.ssh/id_ed25519"
	DefaultKnownHosts  = "~/.ssh/known_hosts"
	DefaultSSHTimeout  = 10 * time.Second
	DefaultKeepAlive   = 15 * time.Second
	DefaultIdentity    = "~/.config/bunker/key.txt"
	DefaultStorageDir  = "~/backups"
	DefaultRetentionD  = 7
	DefaultRetentionW  = 4
	DefaultRetentionM  = 6
	// DefaultMaxAge suits a daily backup: one missed day is flagged by the
	// next morning.
	DefaultMaxAge = 36 * time.Hour
)

type Config struct {
	Servers     map[string]model.ServerSpec `json:"servers" yaml:"servers"`
	Storage     model.StorageSpec           `json:"storage" yaml:"storage"`
	Retention   model.RetentionSpec         `json:"retention" yaml:"retention"`
	Encryption  model.EncryptionSpec        `json:"encryption" yaml:"encryption"`
	Status      model.StatusSpec            `json:"status" yaml:"status"`
	Concurrency int                         `json:"concurrency" yaml:"concurrency"`

	Path string `json:"-"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	cfg.Path = path
	cfg.setDefaults()
	return &cfg, cfg.Validate()
}

func (c *Config) setDefaults() {
	if c.Concurrency == 0 {
		c.Concurrency = DefaultConcurrency
	}
	// No storage at all means local ~/backups. With only s3 set, there is no
	// local copy, so dir must stay empty rather than get the default.
	if c.Storage.Dir == "" && c.Storage.S3 == nil {
		c.Storage.Dir = DefaultStorageDir
	}
	// Resolve the storage root to an absolute path once, here, so every
	// consumer (snapshot writing, the dry-run banner) sees the same real
	// location. A bare "~/backups" left unexpanded would be treated as the
	// relative path "./~/backups" and silently write into the CWD.
	if dir := resolvePath(c.Storage.Dir); dir != "" {
		c.Storage.Dir = dir
	}
	if s3 := c.Storage.S3; s3 != nil {
		NormalizeS3(s3)
	}
	if c.Retention.Daily == 0 {
		c.Retention.Daily = DefaultRetentionD
	}
	if c.Retention.Weekly == 0 {
		c.Retention.Weekly = DefaultRetentionW
	}
	if c.Retention.Monthly == 0 {
		c.Retention.Monthly = DefaultRetentionM
	}
	if c.Encryption.Identity == "" {
		c.Encryption.Identity = DefaultIdentity
	}
	if c.Status.MaxAge == 0 {
		c.Status.MaxAge = model.MaxAge(DefaultMaxAge)
	}
	c.Encryption.Recipient = strings.TrimSpace(c.Encryption.Recipient)

	for name := range c.Servers {
		s := c.Servers[name]
		if s.Agent {
			continue
		}
		if s.SSH.User == "" {
			s.SSH.User = DefaultSSHUser
		}
		if s.SSH.Port == 0 {
			s.SSH.Port = DefaultPort
		}
		if s.SSH.Key == "" {
			s.SSH.Key = DefaultSSHKey
		}
		if s.SSH.KnownHosts == "" {
			s.SSH.KnownHosts = DefaultKnownHosts
		}
		if s.SSH.ConnectTimeout == 0 {
			s.SSH.ConnectTimeout = DefaultSSHTimeout
		}
		if s.SSH.KeepAliveInterval == 0 {
			s.SSH.KeepAliveInterval = DefaultKeepAlive
		}
		c.Servers[name] = s
	}
}

// resolvePath expands a leading ~ and returns an absolute, cleaned path. It
// returns "" if the home directory is unavailable, leaving the caller's value
// untouched so validation can report the real problem.
func resolvePath(p string) string {
	p = pathexp.Expand(strings.TrimSpace(p))
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

func (c *Config) Validate() error {
	if len(c.Servers) == 0 {
		return errors.New("config must define at least one server")
	}
	if c.Concurrency < 1 {
		return errors.New("concurrency must be >= 1")
	}
	if s3 := c.Storage.S3; s3 != nil {
		if err := ValidateS3(s3); err != nil {
			return err
		}
	}
	if r := c.Retention; r.Daily < 0 || r.Weekly < 0 || r.Monthly < 0 {
		return errors.New("retention: daily, weekly and monthly must be 0 or more")
	}
	if r := c.Encryption.Recipient; r != "" {
		if _, err := agekey.ParseRecipient(r); err != nil {
			return fmt.Errorf("encryption.recipient: %w", err)
		}
	}
	for _, name := range c.ServerNames() {
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") || strings.TrimSpace(name) != name {
			return fmt.Errorf("server name %q: must be a plain name, without slashes or spaces around it", name)
		}
		s := c.Servers[name]
		if s.Agent {
			if err := validateAgentServer(name, s, c.Storage.S3 != nil); err != nil {
				return err
			}
			continue
		}
		if err := validateServer(name, &s); err != nil {
			return err
		}
		c.Servers[name] = s
	}
	return nil
}

// validateAgentServer: an agent server is only a name. Its agent.yaml on the
// server says what to back up; here a host, ssh or backup would suggest a
// pull that never happens.
func validateAgentServer(name string, s model.ServerSpec, hasS3 bool) error {
	if s.Host != "" || s.SSH != (model.SSHConfig{}) || s.Backup.Postgres != nil || len(s.Backup.Paths) > 0 {
		return fmt.Errorf("server %q: agent: true takes no host, ssh or backup (the agent's agent.yaml on the server says what to back up)", name)
	}
	if !hasS3 {
		return fmt.Errorf("server %q: agent servers push to S3: set storage.s3 to the same bucket and prefix as its agent.yaml", name)
	}
	return nil
}

// MaxAge is how old a server's newest snapshot may be before status flags
// it: its own max_age, else status.max_age.
func (c *Config) MaxAge(server string) time.Duration {
	if m := c.Servers[server].MaxAge; m > 0 {
		return time.Duration(m)
	}
	return time.Duration(c.Status.MaxAge)
}

// PullServers are the servers this machine backs up over SSH, sorted.
func (c *Config) PullServers() []string {
	var names []string
	for _, n := range c.ServerNames() {
		if !c.Servers[n].Agent {
			names = append(names, n)
		}
	}
	return names
}

// NormalizeS3 trims the endpoint and bucket and turns prefix into "" or
// "x/". The agent config shares it.
func NormalizeS3(s3 *model.S3Spec) {
	s3.Endpoint = strings.TrimRight(strings.TrimSpace(s3.Endpoint), "/")
	s3.Bucket = strings.TrimSpace(s3.Bucket)
	if p := strings.Trim(strings.TrimSpace(s3.Prefix), "/"); p != "" {
		s3.Prefix = p + "/"
	} else {
		s3.Prefix = ""
	}
}

// ValidateS3 checks a normalized S3 spec. The agent config shares it.
func ValidateS3(s *model.S3Spec) error {
	if s.Endpoint == "" {
		return errors.New("storage.s3.endpoint is required (e.g. https://s3.eu-central-1.amazonaws.com)")
	}
	u, err := url.Parse(s.Endpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("storage.s3.endpoint must be a URL starting with https:// or http://: got %q", s.Endpoint)
	}
	if u.Path != "" || u.RawQuery != "" {
		return fmt.Errorf("storage.s3.endpoint must not contain a path: got %q (put the bucket in storage.s3.bucket)", s.Endpoint)
	}
	if s.Bucket == "" {
		return errors.New("storage.s3.bucket is required")
	}
	return nil
}

// validateServer checks one pull server and cleans its paths in place.
func validateServer(name string, s *model.ServerSpec) error {
	if strings.TrimSpace(s.Host) == "" {
		return fmt.Errorf("server %q: host is required", name)
	}
	if s.SSH.Port < 1 || s.SSH.Port > 65535 {
		return fmt.Errorf("server %q: ssh port out of range: %d", name, s.SSH.Port)
	}
	// yaml.v3 already rejects a bare number like "10"; this catches values
	// written with a unit that are too small to ever connect, like "500ms".
	if s.SSH.ConnectTimeout < time.Second {
		return fmt.Errorf("server %q: ssh.connect_timeout must be at least 1s, written with a unit (e.g. 10s, 1m): got %s", name, s.SSH.ConnectTimeout)
	}
	if s.SSH.KeepAliveInterval < time.Second {
		return fmt.Errorf("server %q: ssh.keepalive_interval must be at least 1s, written with a unit (e.g. 15s, 1m): got %s", name, s.SSH.KeepAliveInterval)
	}
	if s.Backup.Postgres == nil && len(s.Backup.Paths) == 0 {
		return fmt.Errorf("server %q: backup must define at least one postgres db or file path", name)
	}
	if pg := s.Backup.Postgres; pg != nil {
		where := fmt.Sprintf("server %q: backup.postgres", name)
		if err := CheckPort(where, pg.Port); err != nil {
			return err
		}
		if err := CheckDatabases(where, pg.Databases); err != nil {
			return err
		}
	}
	paths, err := CleanPaths(fmt.Sprintf("server %q: backup.paths", name), s.Backup.Paths)
	if err != nil {
		return err
	}
	s.Backup.Paths = paths
	return nil
}

// CheckPort accepts 0 (the tool's default) up to 65535. Shared with
// agent.yaml.
func CheckPort(where string, port int) error {
	if port < 0 || port > 65535 {
		return fmt.Errorf("%s: port out of range: %d", where, port)
	}
	return nil
}

// CheckDatabases checks the database names of one Postgres target. Each
// becomes a file name, so a slash or "..", or a name listed twice, is
// refused. Shared with agent.yaml.
func CheckDatabases(where string, dbs []string) error {
	if len(dbs) == 0 {
		return fmt.Errorf("%s: dbs is required", where)
	}
	seen := map[string]bool{}
	for _, db := range dbs {
		if db == "" || strings.ContainsAny(db, "/\\") || db == "." || db == ".." || strings.TrimSpace(db) != db {
			return fmt.Errorf("%s: invalid database name %q", where, db)
		}
		if seen[db] {
			return fmt.Errorf("%s: database %q is listed twice", where, db)
		}
		seen[db] = true
	}
	return nil
}

// CleanPaths checks the folders to archive and returns them cleaned, so
// "/srv/data/" is archived as /srv/data. Each must be absolute, / itself is
// refused, and a path listed twice is an error. Shared with agent.yaml.
func CleanPaths(where string, paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, p := range paths {
		if !path.IsAbs(p) {
			return nil, fmt.Errorf("%s: %q must be an absolute path", where, p)
		}
		clean := path.Clean(p)
		if clean == "/" {
			return nil, fmt.Errorf("%s: refusing to archive / (list the folders you need)", where)
		}
		if seen[clean] {
			return nil, fmt.Errorf("%s: %q is listed twice", where, p)
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out, nil
}

func (c *Config) ServerNames() []string {
	names := make([]string, 0, len(c.Servers))
	for name := range c.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
