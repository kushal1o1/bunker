package backup_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kushal1o1/bunker/internal/backup"
)

// restoreData is what stdResponder produced on the server for each kind.
func restoreData(t *testing.T, id string) []byte {
	t.Helper()
	switch {
	case strings.HasPrefix(id, "postgres/"):
		out, _ := stdResponder("pg_dump")
		return out
	case strings.HasPrefix(id, "files/"):
		out, _ := stdResponder("tar ")
		return out
	}
	t.Fatalf("unexpected artifact %s", id)
	return nil
}

func TestRestoreGivesBackTheServerData(t *testing.T) {
	cfg, res := createSnapshot(t, stdResponder)
	dir := filepath.Join(t.TempDir(), "restore")

	rres, err := (&backup.Restorer{Cfg: cfg}).Restore(context.Background(), "vps-01", res.Snapshot, dir, nil)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !rres.OK() || len(rres.Artifacts) != 2 {
		t.Fatalf("restore not OK: %+v", rres.Artifacts)
	}
	for _, a := range rres.Artifacts {
		got, err := os.ReadFile(a.Path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(restoreData(t, a.Entry.ID)) {
			t.Errorf("%s: restored data differs from what the server sent", a.Entry.ID)
		}
		if fi, _ := os.Stat(a.Path); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, want 0600", a.Entry.ID, fi.Mode().Perm())
		}
	}
}

func TestRestoreLeavesNoFileForCorruptArtifact(t *testing.T) {
	cfg, res := createSnapshot(t, stdResponder)
	path := filepath.Join(res.Dir, res.Artifacts[0].File)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 0xff
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(t.TempDir(), "restore")
	rres, err := (&backup.Restorer{Cfg: cfg}).Restore(context.Background(), "vps-01", res.Snapshot, dir, nil)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if rres.OK() {
		t.Fatal("corrupt snapshot restored as OK")
	}
	bad, good := rres.Artifacts[0], rres.Artifacts[1]
	if bad.Err == nil || bad.Path != "" {
		t.Errorf("corrupt artifact: err=%v path=%q", bad.Err, bad.Path)
	}
	if good.Err != nil {
		t.Errorf("healthy artifact failed: %v", good.Err)
	}
	// Neither the final file nor the .part may be left for the corrupt one.
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && p != good.Path {
			t.Errorf("unexpected file left behind: %s", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRestoreRefusesNonEmptyFolder(t *testing.T) {
	cfg, res := createSnapshot(t, stdResponder)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := (&backup.Restorer{Cfg: cfg}).Restore(context.Background(), "vps-01", res.Snapshot, dir, nil)
	if err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("err = %v, want a not empty error", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("restore wrote into a non-empty folder: %d entries", len(entries))
	}
}

func TestStreamGivesDataAndFailsOnCorruption(t *testing.T) {
	cfg, res := createSnapshot(t, stdResponder)
	rs := &backup.Restorer{Cfg: cfg}
	id := res.Artifacts[0].ID

	var out bytes.Buffer
	if _, err := rs.Stream(context.Background(), "vps-01", res.Snapshot, id, &out); err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if out.String() != string(restoreData(t, id)) {
		t.Error("streamed data differs from what the server sent")
	}

	path := filepath.Join(res.Dir, res.Artifacts[0].File)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 0xff
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	// The exit code is what fails a pipe, so a corrupt artifact must error.
	if _, err := rs.Stream(context.Background(), "vps-01", res.Snapshot, id, io.Discard); err == nil {
		t.Fatal("corrupt artifact streamed without an error")
	}
}
