// Package configcheck checks bunker.yaml or agent.yaml offline: the rules in
// the file, and the files it points to. It never connects anywhere and never
// writes; live checks are `bunker agent check` and a real backup run.
package configcheck

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/kushal1o1/bunker/internal/agekey"
	"github.com/kushal1o1/bunker/internal/agent"
	"github.com/kushal1o1/bunker/internal/backup"
	"github.com/kushal1o1/bunker/internal/config"
	"github.com/kushal1o1/bunker/internal/model"
	"github.com/kushal1o1/bunker/internal/pathexp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
	"gopkg.in/yaml.v3"
)

// Result is one line of `bunker config check`, the same shape as a line of
// `bunker agent check`.
type Result = agent.CheckResult

func ok(name, detail string) Result   { return Result{Level: agent.OK, Name: name, Detail: detail} }
func warn(name, detail string) Result { return Result{Level: agent.Warn, Name: name, Detail: detail} }
func fail(name, detail string) Result { return Result{Level: agent.Fail, Name: name, Detail: detail} }

// IsAgentFile reports whether a YAML document is an agent.yaml: only agent
// configs have a top-level agent: block.
func IsAgentFile(data []byte) bool {
	var top map[string]yaml.Node
	if err := yaml.Unmarshal(data, &top); err != nil {
		return false
	}
	_, found := top["agent"]
	return found
}

// Bunker checks a loaded and valid bunker.yaml against this machine.
func Bunker(cfg *config.Config) []Result {
	pull, agents := 0, 0
	for _, s := range cfg.Servers {
		if s.Agent {
			agents++
		} else {
			pull++
		}
	}
	out := []Result{ok("yaml", fmt.Sprintf("valid: %d server(s) (%d over SSH, %d agent)", pull+agents, pull, agents))}
	out = append(out, checkKeys(cfg.Encryption)...)
	if cfg.Storage.Dir != "" {
		out = append(out, checkStorageDir(cfg.Storage.Dir))
	}
	if cfg.Storage.S3 != nil {
		out = append(out, checkS3Env(cfg.Storage.S3))
	}
	for _, name := range cfg.ServerNames() {
		out = append(out, checkServer(name, cfg.Servers[name]))
	}
	return out
}

// Agent checks a loaded and valid agent.yaml. What it backs up can only be
// checked on the server.
func Agent(cfg *agent.Config) []Result {
	out := []Result{ok("yaml", fmt.Sprintf("valid: agent %s, %d postgres target(s), %d path(s)",
		cfg.Agent.Name, len(cfg.Backup.Postgres), len(cfg.Backup.Paths)))}
	r := cfg.Encryption.Recipient
	out = append(out, ok("recipient", agekey.Describe(r)))
	if !agekey.PostQuantum(r) {
		out = append(out, warn("recipient", "classic key: run 'bunker keygen --rotate' where the private key is, "+
			"then put the new public key here"))
	}
	return append(out, ok("s3", s3Where(cfg.Storage.S3)+" (not contacted)"))
}

// checkKeys covers the identity file and the key backups encrypt to.
func checkKeys(enc model.EncryptionSpec) []Result {
	path := pathexp.Expand(enc.Identity)
	var out []Result
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) && enc.Recipient != "":
		out = append(out, ok("key", "no identity file here: backups encrypt to encryption.recipient, "+
			"verify and restore need the private key"))
	case errors.Is(err, fs.ErrNotExist):
		return append(out, fail("key", path+" does not exist: run 'bunker keygen'"))
	case err != nil:
		return append(out, fail("key", err.Error()))
	default:
		keys, err := backup.LoadKeys(path)
		if err != nil {
			return append(out, fail("key", err.Error()))
		}
		out = append(out, ok("key", fmt.Sprintf("%s: %d key(s), newest %s", path, len(keys), agekey.Kind(keys[0].Recipient.String()))))
		if m := fi.Mode().Perm(); m&0o077 != 0 && runtime.GOOS != "windows" {
			out = append(out, warn("key", fmt.Sprintf("%s is mode %04o, readable by others: run chmod 600 %s", path, m, path)))
		}
	}

	rcpt, err := backup.ResolveRecipient(enc)
	if err != nil {
		return append(out, fail("recipient", err.Error()))
	}
	out = append(out, ok("recipient", "encrypts to "+agekey.Describe(rcpt.String())))
	if !agekey.PostQuantum(rcpt.String()) {
		out = append(out, warn("recipient", agekey.ClassicWarning))
	}
	return out
}

// checkStorageDir does not test writing: that would write. A missing folder
// is fine, the first backup creates it.
func checkStorageDir(dir string) Result {
	fi, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ok("storage", dir+" does not exist yet: the first backup creates it")
	case err != nil:
		return fail("storage", err.Error())
	case !fi.IsDir():
		return fail("storage", dir+" is not a folder")
	}
	return ok("storage", dir+" exists")
}

func checkS3Env(s3 *model.S3Spec) Result {
	where := s3Where(s3)
	if os.Getenv(backup.EnvAccessKey) == "" || os.Getenv(backup.EnvSecretKey) == "" {
		return warn("s3", fmt.Sprintf("%s: %s and %s are not set in this shell, so S3 commands will fail here",
			where, backup.EnvAccessKey, backup.EnvSecretKey))
	}
	return ok("s3", where+": credentials set in the environment (not contacted)")
}

func s3Where(s3 *model.S3Spec) string {
	return "s3://" + s3.Bucket + "/" + s3.Prefix
}

// checkServer checks what an SSH backup of one server needs on this machine:
// its private key and its host in known_hosts.
func checkServer(name string, s model.ServerSpec) Result {
	if s.Agent {
		return ok(name, "agent server: its agent.yaml on the server says what to back up")
	}
	keyPath := pathexp.Expand(s.SSH.Key)
	if err := checkSSHKey(keyPath); err != nil {
		return fail(name, err.Error())
	}
	khPath := pathexp.Expand(s.SSH.KnownHosts)
	known, err := hostKnown(khPath, s.Host, s.SSH.Port)
	if err != nil {
		return fail(name, err.Error())
	}
	hostport := net.JoinHostPort(s.Host, strconv.Itoa(s.SSH.Port))
	if !known {
		return warn(name, fmt.Sprintf("%s is not in %s, so the first backup will fail: connect once with ssh to add it",
			hostport, khPath))
	}
	return ok(name, fmt.Sprintf("ssh key %s readable, %s in known_hosts", filepath.Base(keyPath), hostport))
}

// checkSSHKey parses the private key the same way a backup does. bunker has
// no passphrase setting, so a key with one cannot be used.
func checkSSHKey(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("ssh key: %w", err)
	}
	_, err = ssh.ParsePrivateKey(data)
	var pass *ssh.PassphraseMissingError
	switch {
	case errors.As(err, &pass):
		return fmt.Errorf("ssh key %s has a passphrase: bunker needs a key without one", path)
	case err != nil:
		return fmt.Errorf("ssh key %s: %w", path, err)
	}
	return nil
}

// hostKnown reports whether known_hosts has any key for host:port, without
// connecting: it asks about a throwaway key, and a mismatch means the host is
// listed while no entry at all means it is not.
func hostKnown(path, host string, port int) (bool, error) {
	cb, err := knownhosts.New(path)
	if err != nil {
		return false, fmt.Errorf("known_hosts: %w", err)
	}
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return false, err
	}
	probe, err := ssh.NewPublicKey(pub)
	if err != nil {
		return false, err
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	err = cb(addr, &net.TCPAddr{IP: net.IPv4zero, Port: port}, probe)
	var keyErr *knownhosts.KeyError
	switch {
	case errors.As(err, &keyErr):
		return len(keyErr.Want) > 0, nil
	case err != nil:
		return false, fmt.Errorf("known_hosts %s: %w", path, err)
	}
	// A random key that matches is impossible; treat it as listed.
	return true, nil
}
