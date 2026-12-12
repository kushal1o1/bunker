package backup

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/kushal1o1/bunker/internal/execx"
)

// The exact command strings sent over SSH. A change here changes what runs
// on every server, so it must be deliberate.
func TestArtifactCommandsOverSSH(t *testing.T) {
	cases := []struct {
		art  Artifact
		want string
	}{
		{&PostgresArtifact{DB: "shop_db"}, "pg_dump -Fc -w shop_db"},
		{&PostgresArtifact{DB: "shop_db", Host: "127.0.0.1", Port: 5433, User: "bunker"},
			"pg_dump -Fc -w -h 127.0.0.1 -p 5433 -U bunker shop_db"},
		{&FilesArtifact{RemotePath: "/var/www/shop/uploads"}, "tar -C /var/www/shop -cf - uploads"},
		{&FilesArtifact{RemotePath: "/srv/my files/$HOME"}, "tar -C '/srv/my files' -cf - '$HOME'"},
		{&FilesArtifact{RemotePath: "/data"}, "tar -C / -cf - data"},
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
