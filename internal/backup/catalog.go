package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// SnapshotStatus says whether a stored snapshot is complete. It reflects the
// manifest only; proving the artifacts are readable is Verify's job.
type SnapshotStatus int

const (
	// Complete: manifest.json is present and passes ReadManifest.
	Complete SnapshotStatus = iota
	// NoManifest: the directory has no manifest. Run deletes a failed
	// snapshot, so this is what a killed process leaves behind.
	NoManifest
	// BadManifest: a manifest exists but cannot be parsed or is incomplete.
	BadManifest
)

func (s SnapshotStatus) String() string {
	switch s {
	case Complete:
		return "complete"
	case NoManifest:
		return "no manifest"
	case BadManifest:
		return "bad manifest"
	default:
		return "unknown"
	}
}

// SnapshotInfo describes one snapshot directory in local storage.
type SnapshotInfo struct {
	ID       string
	Created  time.Time // parsed from ID, UTC
	Status   SnapshotStatus
	Manifest *Manifest // nil unless Complete
	Err      error     // why the manifest is bad, for BadManifest
}

// Size is the total recorded artifact size, or 0 without a valid manifest.
func (s SnapshotInfo) Size() int64 {
	if s.Manifest == nil {
		return 0
	}
	return totalSize(s.Manifest.Artifacts)
}

// ListSnapshots returns the snapshots stored for one server, newest first.
// Only directories named like a snapshot ID are considered; anything else in
// the server folder is ignored. A server with no folder yet has no snapshots,
// which is not an error.
func ListSnapshots(storageDir, server string) ([]SnapshotInfo, error) {
	ids, err := snapshotIDs(storageDir, server)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(storageDir, server)
	out := make([]SnapshotInfo, 0, len(ids))
	for _, id := range ids {
		created, _ := time.Parse(snapshotLayout, id)
		info := SnapshotInfo{ID: id, Created: created}
		man, err := ReadManifest(ManifestPath(filepath.Join(dir, id)))
		switch {
		case err == nil:
			info.Status, info.Manifest = Complete, man
		case errors.Is(err, fs.ErrNotExist):
			info.Status = NoManifest
		default:
			info.Status, info.Err = BadManifest, err
		}
		out = append(out, info)
	}
	return out, nil
}

// snapshotIDs lists the snapshot folders of one server, newest first.
// Entries that are not snapshot IDs are ignored.
func snapshotIDs(storageDir, server string) ([]string, error) {
	dir := filepath.Join(storageDir, server)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	var ids []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := time.Parse(snapshotLayout, e.Name()); err != nil {
			continue
		}
		ids = append(ids, e.Name())
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	return ids, nil
}

// DeleteSnapshot removes one snapshot directory. The ID must be a real
// snapshot ID, so a bad value can never turn into a path outside the
// server's folder (e.g. "..", "" or "../other").
func DeleteSnapshot(storageDir, server, snapshot string) error {
	if _, err := time.Parse(snapshotLayout, snapshot); err != nil {
		return fmt.Errorf("refusing to delete %q: not a snapshot id", snapshot)
	}
	if server == "" || server != filepath.Base(server) || server == "." || server == ".." {
		return fmt.Errorf("refusing to delete from server %q: not a plain name", server)
	}
	dir := SnapshotDir(storageDir, server, snapshot)
	// The manifest goes first: if the rest fails, what is left has no
	// manifest and never looks complete.
	if err := os.Remove(ManifestPath(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete %s/%s: %w", server, snapshot, err)
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("delete %s/%s: %w", server, snapshot, err)
	}
	return nil
}
