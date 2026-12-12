package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/kushal1o1/bunker/internal/execx"
)

// The exact command strings sent over SSH. A change here changes what runs
// on every server, so it must be deliberate.
func TestArtifactCommandsOverSSH(t *testing.T) {
	cases := []struct {
		art  Artifact
		want string
	}{
		{&PostgresArtifact{DB: "shop_db"}, "pg_dump -Fc -w -- shop_db"},
		{&PostgresArtifact{DB: "shop_db", Host: "127.0.0.1", Port: 5433, User: "bunker"},
			"pg_dump -Fc -w -h 127.0.0.1 -p 5433 -U bunker -- shop_db"},
		{&FilesArtifact{RemotePath: "/var/www/shop/uploads"}, "tar -C /var/www/shop -cf - -- uploads"},
		{&FilesArtifact{RemotePath: "/srv/my files/$HOME"}, "tar -C '/srv/my files' -cf - -- '$HOME'"},
		{&FilesArtifact{RemotePath: "/data"}, "tar -C / -cf - -- data"},
		// Names that look like options stay names: bunker never writes on
		// the server.
		{&PostgresArtifact{DB: "--file=/tmp/x"}, "pg_dump -Fc -w -- --file=/tmp/x"},
		{&FilesArtifact{RemotePath: "/srv/--checkpoint-action=exec=sh"}, "tar -C /srv -cf - -- --checkpoint-action=exec=sh"},
	}
	for _, tc := range cases {
		if got := execx.ShellJoin(tc.art.Argv()); got != tc.want {
			t.Errorf("%s: command = %q, want %q", tc.art.ID(), got, tc.want)
		}
	}
}

// noExec fails the test if a command is run.
type noExec struct{ t *testing.T }

func (n noExec) Exec(context.Context, []string) (execx.Process, error) {
	n.t.Fatal("a command ran, but the snapshot should have been refused first")
	return nil, nil
}

// Two targets saved under one file name: the second overwrote the first and
// the run still succeeded. Regression test: the snapshot is refused before
// any command runs or anything is written.
func TestTakeSnapshotRefusesCollidingTargets(t *testing.T) {
	cases := []struct {
		name string
		arts []Artifact
		want string
	}{
		{"paths", []Artifact{&FilesArtifact{RemotePath: "/srv/a-b"}, &FilesArtifact{RemotePath: "/srv/a/b"}},
			"files/srv/a-b and files/srv/a/b would both be saved as files/srv-a-b.tar.zst.age"},
		{"same db", []Artifact{&PostgresArtifact{DB: "shop"}, &PostgresArtifact{DB: "shop"}},
			"postgres/shop is listed twice"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			_, err := TakeSnapshot(context.Background(), noExec{t}, &LocalStore{Dir: dir}, "web", tc.arts, nil, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Errorf("refused snapshot still wrote %d entries to storage", len(entries))
			}
		})
	}
}

// okExec answers every command with a few bytes of output.
type okExec struct{}

type okProc struct{ r io.Reader }

func (p okProc) Stdout() io.Reader { return p.r }
func (okProc) Wait() error         { return nil }
func (okProc) Kill() error         { return nil }

func (okExec) Exec(context.Context, []string) (execx.Process, error) {
	return okProc{strings.NewReader("dump")}, nil
}

// failExec fails every command.
type failExec struct{}

func (failExec) Exec(context.Context, []string) (execx.Process, error) {
	return nil, errors.New("connection lost")
}

// Snapshot IDs have one-second resolution. Regression test: a second run in
// the same second shared the first one's folder, and when it failed its
// cleanup deleted the first, complete snapshot.
func TestFailedRunInSameSecondKeepsEarlierSnapshot(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	st := &LocalStore{Dir: t.TempDir()}
	ctx := context.Background()
	arts := []Artifact{&PostgresArtifact{DB: "shop"}}

	first, err := TakeSnapshot(ctx, okExec{}, st, "web", arts, id.Recipient(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TakeSnapshot(ctx, failExec{}, st, "web", arts, id.Recipient(), nil); err == nil {
		t.Fatal("second run: want an error")
	}
	if _, err := st.Manifest(ctx, "web", first.Snapshot); err != nil {
		t.Fatalf("first, complete snapshot %s is gone: %v", first.Snapshot, err)
	}
}

// A taken ID moves to the next second, locally by an atomic folder claim and
// on S3 by the listed IDs.
func TestReserveSnapshotSkipsTakenIDs(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 17, 3, 0, 0, 0, time.UTC)

	local := &LocalStore{Dir: t.TempDir()}
	a, err := reserveSnapshot(ctx, local, "web", now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := reserveSnapshot(ctx, local, "web", now)
	if err != nil {
		t.Fatal(err)
	}
	if a != "2026-10-17T03-00-00" || b != "2026-10-17T03-00-01" {
		t.Errorf("local: got %s then %s, want 03-00-00 then 03-00-01", a, b)
	}

	remote := listedIDs{ids: []string{"2026-10-17T03-00-00", "2026-10-17T03-00-01"}}
	c, err := reserveSnapshot(ctx, remote, "web", now)
	if err != nil || c != "2026-10-17T03-00-02" {
		t.Errorf("s3: got %s, %v; want 2026-10-17T03-00-02", c, err)
	}
}

// listedIDs is a store that can only list IDs, like S3 for reserveSnapshot.
type listedIDs struct {
	Store
	ids []string
}

func (l listedIDs) SnapshotIDs(context.Context, string) ([]string, error) { return l.ids, nil }
