package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kushal1o1/bunker/internal/agekey"
	"github.com/kushal1o1/bunker/internal/config"
	"github.com/kushal1o1/bunker/internal/pathexp"
)

// RestoredArtifact is the outcome for one artifact of a restore.
type RestoredArtifact struct {
	Entry ArtifactEntry
	// Path is the restored file. It exists only when Err is nil.
	Path string
	Err  error
}

// RestoreResult summarizes one restore.
type RestoreResult struct {
	Server    string
	Snapshot  string
	Where     string // the store read from: a path or s3://bucket/prefix
	Dir       string // the folder restored into
	Artifacts []RestoredArtifact
}

// OK reports whether every selected artifact was restored.
func (r *RestoreResult) OK() bool {
	if r == nil {
		return false
	}
	for _, a := range r.Artifacts {
		if a.Err != nil {
			return false
		}
	}
	return true
}

type Restorer struct {
	Cfg *config.Config
	// Store is where the snapshot is read from. Nil means the primary store,
	// as in Verifier.
	Store Store
}

// Restore decrypts a snapshot into dir, which must not exist or be empty.
// only selects artifacts by manifest ID; empty means all of them.
//
// Restore never writes to a server. It gives back plain files, and a person
// with admin rights on the server puts them back:
//
//	postgres/<db>.dump    pg_dump -Fc output, for pg_restore
//	files/<path>.tar      tar as created on the server, not extracted
//
// Every artifact is checked the same way as in Verify while it is written to
// <name>.part, and renamed to its final name only when size, SHA-256 and
// decryption all pass. A failed artifact leaves no file behind. The output is
// not encrypted, so the folder and files are private to the user (0700, 0600).
//
// Everything that can be checked up front is checked before the first write:
// the snapshot, the key, the selected IDs, the artifact names and the folder.
func (rs *Restorer) Restore(ctx context.Context, server, snapshot, dir string, only []string) (*RestoreResult, error) {
	snap, err := openSnapshot(ctx, rs.Cfg, rs.Store, server, snapshot)
	if err != nil {
		return nil, err
	}
	if !snap.found {
		return nil, fmt.Errorf("no key in %s matches manifest recipient %s",
			pathexp.Expand(rs.Cfg.Encryption.Identity), agekey.Short(snap.man.Recipient))
	}

	entries, err := selectArtifacts(snap.man.Artifacts, only)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		if names[i], err = restoredName(e.File); err != nil {
			return nil, err
		}
	}
	if err := prepareRestoreDir(dir); err != nil {
		return nil, err
	}

	res := &RestoreResult{Server: server, Snapshot: snapshot, Where: snap.store.Where(), Dir: dir}
	for i, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := filepath.Join(dir, names[i])
		err := restoreArtifact(ctx, snap, server, snapshot, entry, path)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		ra := RestoredArtifact{Entry: entry, Err: err}
		if err == nil {
			ra.Path = path
		}
		res.Artifacts = append(res.Artifacts, ra)
	}
	return res, nil
}

// Stream decrypts one artifact into w, for a pipe into pg_restore or tar.
//
// Unlike Restore, the data cannot be checked before it is used: w receives
// it as it is decrypted. age checks every chunk before releasing it, so
// corrupt data never reaches w, but data before a bad chunk already has. Any
// failure (size, SHA-256, decryption) is returned, and the caller must exit
// non-zero so the pipe can fail.
func (rs *Restorer) Stream(ctx context.Context, server, snapshot, id string, w io.Writer) (ArtifactEntry, error) {
	snap, err := openSnapshot(ctx, rs.Cfg, rs.Store, server, snapshot)
	if err != nil {
		return ArtifactEntry{}, err
	}
	if !snap.found {
		return ArtifactEntry{}, fmt.Errorf("no key in %s matches manifest recipient %s",
			pathexp.Expand(rs.Cfg.Encryption.Identity), agekey.Short(snap.man.Recipient))
	}
	entries, err := selectArtifacts(snap.man.Artifacts, []string{id})
	if err != nil {
		return ArtifactEntry{}, err
	}
	entry := entries[0]

	r, err := snap.store.Open(ctx, server, snapshot, entry.File)
	if err != nil {
		return entry, err
	}
	defer r.Close()
	sizeOK, sumOK, _, err := checkArtifact(ctxReader{ctx, r}, entry, snap.key.Identity, w)
	return entry, artifactError(sizeOK, sumOK, err)
}

// artifactError turns checkArtifact's verdicts into one error, nil when the
// artifact passed every check.
func artifactError(sizeOK, sumOK bool, err error) error {
	switch {
	case sizeOK && !sumOK:
		return errors.New("SHA-256 does not match the manifest")
	case !sizeOK && err == nil:
		return errors.New("size does not match the manifest")
	}
	return err
}

// selectArtifacts keeps the artifacts named in only, in manifest order. An
// unknown ID is an error that lists the IDs the snapshot has.
func selectArtifacts(all []ArtifactEntry, only []string) ([]ArtifactEntry, error) {
	if len(only) == 0 {
		return all, nil
	}
	want := map[string]bool{}
	for _, id := range only {
		want[id] = true
	}
	var picked []ArtifactEntry
	for _, e := range all {
		if want[e.ID] {
			picked = append(picked, e)
			delete(want, e.ID)
		}
	}
	if len(want) > 0 {
		var missing, have []string
		for id := range want {
			missing = append(missing, id)
		}
		for _, e := range all {
			have = append(have, e.ID)
		}
		sort.Strings(missing)
		return nil, fmt.Errorf("no artifact %s in this snapshot (it has: %s)",
			strings.Join(missing, ", "), strings.Join(have, ", "))
	}
	return picked, nil
}

// restoredName is the artifact's file name without ".zst.age". The name comes
// from the manifest, so it must stay inside the restore folder.
func restoredName(file string) (string, error) {
	name, ok := strings.CutSuffix(file, ".zst.age")
	if !ok || name == "" {
		return "", fmt.Errorf("artifact %q: not a .zst.age file", file)
	}
	if !filepath.IsLocal(filepath.FromSlash(name)) {
		return "", fmt.Errorf("artifact %q: path leaves the restore folder", file)
	}
	return filepath.FromSlash(name), nil
}

// prepareRestoreDir creates dir, or accepts it when it exists and is empty,
// so a restore never mixes with other files.
func prepareRestoreDir(dir string) error {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.MkdirAll(dir, 0o700)
	case err != nil:
		return err
	case len(entries) > 0:
		return fmt.Errorf("%s is not empty: restore into a new or empty folder", dir)
	}
	return nil
}

// restoreArtifact writes one artifact to path via path+".part".
func restoreArtifact(ctx context.Context, snap *openedSnapshot, server, snapshot string, entry ArtifactEntry, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	r, err := snap.store.Open(ctx, server, snapshot, entry.File)
	if err != nil {
		return err
	}
	defer r.Close()

	part := path + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	sizeOK, sumOK, _, err := checkArtifact(ctxReader{ctx, r}, entry, snap.key.Identity, f)
	err = artifactError(sizeOK, sumOK, err)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	return os.Rename(part, path)
}

// ctxReader stops a read as soon as ctx is done. A local file does not watch
// ctx itself, and a large artifact would otherwise finish after Ctrl-C.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
