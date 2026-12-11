package configcheck

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"filippo.io/age"
	"github.com/kushal1o1/bunker/internal/agent"
	"github.com/kushal1o1/bunker/internal/model"
	"golang.org/x/crypto/ssh"
)

func TestHostKnown(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	line := string(ssh.MarshalAuthorizedKey(key))
	kh := filepath.Join(t.TempDir(), "known_hosts")
	data := "203.0.113.10 " + line + "[203.0.113.11]:2222 " + line
	if err := os.WriteFile(kh, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		host string
		port int
		want bool
	}{
		{"203.0.113.10", 22, true},
		{"203.0.113.11", 2222, true},
		{"203.0.113.11", 22, false}, // listed only on another port
		{"203.0.113.99", 22, false},
	} {
		got, err := hostKnown(kh, tc.host, tc.port)
		if err != nil {
			t.Fatalf("%s:%d: %v", tc.host, tc.port, err)
		}
		if got != tc.want {
			t.Errorf("%s:%d known = %v, want %v", tc.host, tc.port, got, tc.want)
		}
	}
}

func TestCheckKeys(t *testing.T) {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	other, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "key.txt")
	if err := os.WriteFile(path, []byte(id.String()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	levels := func(rs []Result) map[string]agent.Level {
		m := map[string]agent.Level{}
		for _, r := range rs {
			if r.Level > m[r.Name] {
				m[r.Name] = r.Level
			}
		}
		return m
	}

	// A key file others can read is a warning, not a failure.
	got := levels(checkKeys(model.EncryptionSpec{Identity: path}))
	if got["key"] != agent.Warn || got["recipient"] != agent.OK {
		t.Errorf("mode 0644: got %v", got)
	}

	// A recipient no key in the file can open must fail: backups would be lost.
	got = levels(checkKeys(model.EncryptionSpec{Identity: path, Recipient: other.Recipient().String()}))
	if got["recipient"] != agent.Fail {
		t.Errorf("mismatched recipient: got %v", got)
	}

	// No key file and no recipient: nothing to encrypt to.
	got = levels(checkKeys(model.EncryptionSpec{Identity: path + ".missing"}))
	if got["key"] != agent.Fail {
		t.Errorf("missing key: got %v", got)
	}
}
