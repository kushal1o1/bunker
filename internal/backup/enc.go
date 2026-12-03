package backup

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"
	"github.com/kushal1o1/bunker/internal/agekey"
	"github.com/kushal1o1/bunker/internal/model"
	"github.com/kushal1o1/bunker/internal/pathexp"
)

// LoadRecipient parses the age identity file and returns the corresponding
// public recipient used for encryption.
func LoadRecipient(identityPath string) (agekey.Recipient, error) {
	key, err := LoadIdentity(identityPath)
	if err != nil {
		return nil, err
	}
	return key.Recipient, nil
}

// ResolveRecipient returns the public key backups are encrypted to.
//
// Without encryption.recipient it is the public half of the newest key in
// the identity file. With it, the identity file is optional: when it is
// present on this machine one of its keys must match, so a typo in recipient
// cannot produce backups that the keys you hold cannot open. After
// `keygen --rotate` the old key is still in the file, so a recipient that
// was not updated yet keeps working.
func ResolveRecipient(enc model.EncryptionSpec) (agekey.Recipient, error) {
	identityPath := pathexp.Expand(enc.Identity)
	if enc.Recipient == "" {
		return LoadRecipient(identityPath)
	}
	rcpt, err := agekey.ParseRecipient(enc.Recipient)
	if err != nil {
		return nil, fmt.Errorf("encryption.recipient: %w", err)
	}
	if _, err := os.Stat(identityPath); errors.Is(err, fs.ErrNotExist) {
		return rcpt, nil
	}
	keys, err := LoadKeys(identityPath)
	if err != nil {
		return nil, err
	}
	if _, ok := KeyFor(keys, rcpt.String()); !ok {
		return nil, fmt.Errorf("encryption.recipient %s does not match any key in %s (newest: %s): "+
			"backups would not open with your keys; fix one of them",
			agekey.Short(rcpt.String()), identityPath, agekey.Short(keys[0].Recipient.String()))
	}
	return rcpt, nil
}

// LoadIdentity returns the newest key in the identity file: the first one.
// New backups are encrypted to it.
func LoadIdentity(identityPath string) (agekey.Key, error) {
	keys, err := LoadKeys(identityPath)
	if err != nil {
		return agekey.Key{}, err
	}
	return keys[0], nil
}

// LoadKeys returns every key in the identity file, newest first. After
// `keygen --rotate` it holds the new key and the older ones, so snapshots
// made before the rotation still verify.
func LoadKeys(identityPath string) ([]agekey.Key, error) {
	data, err := os.ReadFile(identityPath)
	if err != nil {
		return nil, fmt.Errorf("read age identity %q (run 'bunker keygen' to create it): %w", identityPath, err)
	}
	ids, err := age.ParseIdentities(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("parse age identity %q: %w", identityPath, err)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("age identity %q contains no identities", identityPath)
	}
	keys := make([]agekey.Key, 0, len(ids))
	for _, id := range ids {
		key, err := agekey.NewKey(id)
		if err != nil {
			return nil, fmt.Errorf("age identity %q: %w", identityPath, err)
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// KeyFor returns the key whose public key is recipient.
func KeyFor(keys []agekey.Key, recipient string) (agekey.Key, bool) {
	for _, k := range keys {
		if k.Recipient.String() == recipient {
			return k, true
		}
	}
	return agekey.Key{}, false
}

// GenerateIdentity writes a fresh post-quantum age keypair to path (0600) and returns the
// public key. It refuses to touch an existing file.
func GenerateIdentity(path string) (string, error) {
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("identity already exists at %q (remove it first or use --force)", path)
	}
	return ReplaceIdentity(path)
}

// ReplaceIdentity writes a fresh post-quantum age keypair to path (0600), replacing any
// file already there, and returns the public key. The new key goes to a
// temporary file that is renamed over the old one, so a failed write never
// leaves the path without a key.
func ReplaceIdentity(path string) (string, error) {
	// A post-quantum key: classic X25519 keys could be broken by a future
	// quantum computer, and backups are kept for a long time.
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return "", fmt.Errorf("generate age identity: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create config dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".key-*.tmp")
	if err != nil {
		return "", fmt.Errorf("write identity: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	if err := writeKey(tmp, id.String()+"\n"); err != nil {
		return "", fmt.Errorf("write identity: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", fmt.Errorf("write identity: %w", err)
	}
	return id.Recipient().String(), nil
}

// RotateIdentity adds a new post-quantum key at the top of the identity file
// and keeps every key already there, so new backups use the new key while
// older snapshots still verify. It returns the new public key and how many
// older keys were kept. The file is replaced atomically.
func RotateIdentity(path string) (pub string, kept int, err error) {
	old, err := LoadKeys(path)
	if err != nil {
		return "", 0, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", 0, err
	}
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return "", 0, fmt.Errorf("generate age identity: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".key-*.tmp")
	if err != nil {
		return "", 0, fmt.Errorf("write identity: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	content := id.String() + "\n" + strings.TrimRight(string(data), "\n") + "\n"
	if err := writeKey(tmp, content); err != nil {
		return "", 0, fmt.Errorf("write identity: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", 0, fmt.Errorf("write identity: %w", err)
	}
	return id.Recipient().String(), len(old), nil
}

// writeKey writes data to f with mode 0600, syncs and closes it.
func writeKey(f *os.File, data string) error {
	err := f.Chmod(0o600)
	if err == nil {
		_, err = f.WriteString(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// FindIdentity returns the public key of the identity at identityPath.
func FindIdentity(identityPath string) (string, error) {
	key, err := LoadIdentity(identityPath)
	if err != nil {
		return "", err
	}
	return key.Recipient.String(), nil
}
