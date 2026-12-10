package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
	"github.com/kushal1o1/bunker/internal/agekey"
	"github.com/kushal1o1/bunker/internal/config"
	"github.com/kushal1o1/bunker/internal/pathexp"
)

// ArtifactStatus is the per-artifact outcome of one verify pass. NoKey is set
// when the snapshot's recipient does not match the local identity; decrypt is
// then impossible by construction, so it is reported as NO KEY rather than a
// corruption FAIL.
type ArtifactStatus struct {
	Entry     ArtifactEntry
	Path      string
	SizeOK    bool
	SumOK     bool
	DecryptOK bool
	NoKey     bool
	Err       error
}

// VerifyResult summarizes one snapshot verification.
type VerifyResult struct {
	Server    string
	Snapshot  string
	Dir       string // local snapshot folder, "" for S3
	Where     string // the store: a path or s3://bucket/prefix
	Recipient string // recipient recorded in the manifest
	KeyID     string // the local key used: the one matching Recipient, else the newest
	NoKey     bool
	Artifacts []ArtifactStatus
}

// OK reports whether every artifact passed every applicable check. A snapshot
// with no matching key is not OK: verification exists to prove the data is
// readable, and it is not.
func (vr *VerifyResult) OK() bool {
	if vr == nil {
		return false
	}
	for _, a := range vr.Artifacts {
		if a.NoKey || !a.SizeOK || !a.SumOK || !a.DecryptOK {
			return false
		}
	}
	return true
}

type Verifier struct {
	Cfg *config.Config
	// Store is where the snapshot is read from. Nil means the primary store:
	// local when there is a local folder, otherwise S3.
	Store Store
	Logf  func(format string, args ...any)
}

// Verify checks one stored snapshot:
//
//  1. manifest parses (ParseManifest) and its recipient matches the local identity
//  2. every artifact exists at the recorded size
//  3. every artifact's SHA-256 matches the manifest
//  4. every artifact decrypts and fully zstd-decodes to io.Discard
//
// Each artifact is read exactly once: the bytes are hashed and counted while
// they are decrypted, so an S3 snapshot is downloaded once, never saved.
//
// Decrypt is skipped wholesale when no key matches (res.NoKey): retrying
// twenty files against the wrong recipient would only answer the question the
// recipient check already answered.
//
// TODO: pg_restore --list over the decrypted dump to prove the -Fc custom
// format archive is structurally valid. Deferred because pg_restore is not on PATH on this
// machine and would pull a Postgres client dependency into bunker.
//
// TODO: a full restore into a throwaway database later .
func (v *Verifier) Verify(ctx context.Context, server, snapshot string) (*VerifyResult, error) {
	snap, err := openSnapshot(ctx, v.Cfg, v.Store, server, snapshot)
	if err != nil {
		return nil, err
	}
	store, man, key, found := snap.store, snap.man, snap.key, snap.found

	res := &VerifyResult{
		Server:    server,
		Snapshot:  snapshot,
		Where:     store.Where(),
		Recipient: man.Recipient,
		KeyID:     key.Recipient.String(),
		NoKey:     !found,
	}
	if l, ok := store.(*LocalStore); ok {
		res.Dir = SnapshotDir(l.Dir, server, snapshot)
	}
	decryptWith := key.Identity
	if res.NoKey {
		decryptWith = nil
	}

	for _, entry := range man.Artifacts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		st := ArtifactStatus{Entry: entry, Path: artifactPath(store, server, snapshot, entry.File), NoKey: res.NoKey}
		r, err := store.Open(ctx, server, snapshot, entry.File)
		if err != nil {
			st.Err = err
			res.Artifacts = append(res.Artifacts, st)
			continue
		}
		st.SizeOK, st.SumOK, st.DecryptOK, st.Err = checkArtifact(r, entry, decryptWith, io.Discard)
		r.Close()
		res.Artifacts = append(res.Artifacts, st)
	}

	if v.Logf != nil {
		v.Logf("  manifest recipient  %s", agekey.Describe(res.Recipient))
		if res.NoKey {
			v.Logf("  local identity      %s  (NO KEY: decrypt skipped)", agekey.Short(res.KeyID))
		} else {
			v.Logf("  local identity      %s", agekey.Short(res.KeyID))
		}
	}
	return res, nil
}

// openedSnapshot is a stored snapshot ready to read: its store, its manifest
// and the local key for the manifest's recipient.
type openedSnapshot struct {
	store Store
	man   *Manifest
	key   agekey.Key
	// found is false when no local key matches the recipient; key is then
	// the newest key in the file.
	found bool
}

// openSnapshot finds a snapshot's manifest and the key it was encrypted to.
// store nil means the primary store. Verify and restore both start here, so
// they always agree on which snapshot and which key.
func openSnapshot(ctx context.Context, cfg *config.Config, store Store, server, snapshot string) (*openedSnapshot, error) {
	if _, ok := cfg.Servers[server]; !ok {
		return nil, fmt.Errorf("unknown server %q (try: bunker server list)", server)
	}
	if err := checkNames(server, snapshot); err != nil {
		return nil, fmt.Errorf("no such snapshot: %s/%s", server, snapshot)
	}

	if store == nil {
		stores, err := OpenStores(cfg)
		if err != nil {
			return nil, err
		}
		store = stores.Primary()
	}

	man, err := store.Manifest(ctx, server, snapshot)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("no such snapshot: %s/%s in %s (%w)", server, snapshot, store.Where(), err)
		}
		return nil, err
	}

	keys, err := LoadKeys(pathexp.Expand(cfg.Encryption.Identity))
	if err != nil {
		return nil, err
	}
	// The key this snapshot was encrypted to, from every key in the file:
	// after `keygen --rotate` older snapshots use an older key.
	key, found := KeyFor(keys, man.Recipient)
	if !found {
		key = keys[0]
	}
	return &openedSnapshot{store: store, man: man, key: key, found: found}, nil
}

// artifactPath names an artifact for humans: a file path or an s3:// URL.
func artifactPath(store Store, server, snapshot, file string) string {
	if l, ok := store.(*LocalStore); ok {
		return filepath.Join(SnapshotDir(l.Dir, server, snapshot), file)
	}
	return store.Where() + server + "/" + snapshot + "/" + file
}

// checkArtifact reads one artifact once. The bytes are counted and hashed as
// they pass through decryption, and whatever decryption did not consume is
// drained afterwards, so size and SHA-256 always cover the whole file even
// when decryption stops early on corrupt data.
//
// id is nil when no key matches; then only size and SHA-256 are checked.
// Decryption proves the artifact is readable: age, then zstd into dst.
// Verify passes io.Discard; restore passes the file being written. Both
// formats put headers and trailers around the payload, so a partial copy
// fails here even if its first bytes look fine.
func checkArtifact(r io.Reader, entry ArtifactEntry, id age.Identity, dst io.Writer) (sizeOK, sumOK, decryptOK bool, err error) {
	h := sha256.New()
	counted := &countWriter{}
	tee := io.TeeReader(r, io.MultiWriter(h, counted))

	var decErr error
	if id != nil {
		decErr = decrypt(tee, id, dst)
	}
	if _, err := io.Copy(io.Discard, tee); err != nil {
		return false, false, false, fmt.Errorf("read %s: %w", entry.File, err)
	}

	sizeOK = counted.n == entry.Size
	sumOK = sizeOK && hex.EncodeToString(h.Sum(nil)) == entry.SHA256
	if id == nil {
		return sizeOK, sumOK, false, nil
	}
	return sizeOK, sumOK, decErr == nil, decErr
}

// decrypt writes the plain data of one artifact to dst.
func decrypt(r io.Reader, id age.Identity, dst io.Writer) error {
	ar, err := age.Decrypt(r, id)
	if err != nil {
		return fmt.Errorf("age decrypt: %w", err)
	}
	zr, err := zstd.NewReader(ar)
	if err != nil {
		return fmt.Errorf("zstd init: %w", err)
	}
	defer zr.Close()
	if _, err := io.Copy(dst, zr); err != nil {
		return fmt.Errorf("decompress: %w", err)
	}
	return nil
}
