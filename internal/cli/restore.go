package cli

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/kushal1o1/bunker/internal/backup"
	"github.com/kushal1o1/bunker/internal/config"
	"github.com/spf13/cobra"
)

func newBackupRestoreCmd() *cobra.Command {
	var (
		to     string
		only   []string
		remote bool
		stdout bool
	)
	cmd := &cobra.Command{
		Use:   "restore <server> <snapshot|latest> (--to <dir> | --stdout --only <id>)",
		Short: "decrypt a snapshot into a local folder, checked like verify",
		Long: `Decrypt one stored snapshot into a local folder. bunker never writes to
servers: restore gives back plain files, and someone with admin rights on the
server puts them back. The commands for that are printed at the end.

Each artifact is checked like in verify (size, SHA-256, decryption) and only
kept when every check passes. The folder must not exist or be empty.

  postgres/<db>.dump    pg_dump custom format, for pg_restore
  files/<path>.tar      tar as made on the server, not extracted

The files are not encrypted. They are created readable only by the current
user; delete them when done.

--stdout streams one artifact (pick it with --only) for a pipe into
pg_restore or tar, for example over the admin's own ssh. A stream cannot be
checked before it is used: a failure stops it and exits 1, but data before
the failure was already sent. Restore into a new database, and run verify
first for anything important.

"latest" is the newest complete snapshot. Reads local storage, or S3 when it
is the only store. With both, --remote reads the S3 copy. Servers with
agent: true are always read from S3.`,
		Example: `  # everything from the newest snapshot
  bunker backup restore my-vps latest --to ./restore

  # one database from a given snapshot
  bunker backup list my-vps
  bunker backup restore my-vps 2026-10-17T09-12-03 --to ./restore --only postgres/shop_db

  # the S3 copy instead of the local one
  bunker backup restore my-vps latest --to ./restore --remote

  # stream one database into a new database on the server
  ssh admin@my-vps 'createdb shop_db_restored'
  bunker backup restore my-vps latest --only postgres/shop_db --stdout \
    | ssh admin@my-vps 'pg_restore -d shop_db_restored'`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRestore(cmd, args[0], args[1], to, only, remote, stdout)
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "folder to restore into; must not exist or be empty")
	cmd.Flags().StringArrayVar(&only, "only", nil, "restore only this artifact ID, for example postgres/shop_db (repeatable)")
	cmd.Flags().BoolVar(&remote, "remote", false, "restore the copy in s3 (when storage has both)")
	cmd.Flags().BoolVar(&stdout, "stdout", false, "stream one artifact (--only) to stdout, for a pipe")
	return cmd
}

// stdoutIsTerminal reports whether stdout is an interactive terminal. A var
// so tests can force it.
var stdoutIsTerminal = func() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func runRestore(cmd *cobra.Command, server, snapshot, to string, only []string, remote, stdout bool) error {
	switch {
	case to != "" && stdout:
		return fmt.Errorf("use either --to <dir> or --stdout, not both")
	case to == "" && !stdout:
		return fmt.Errorf("--to <dir> or --stdout is required")
	}
	if stdout {
		if len(only) != 1 {
			return fmt.Errorf("--stdout needs exactly one --only <id>: a stream carries one artifact")
		}
		if stdoutIsTerminal() {
			return fmt.Errorf("--stdout needs a pipe, for example: ... --stdout | pg_restore -d <database>")
		}
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if _, ok := cfg.Servers[server]; !ok {
		return fmt.Errorf("unknown server %q (try: bunker server list)", server)
	}
	stores, err := openStores(cmd.Context(), cfg, false)
	if err != nil {
		return err
	}
	store, err := snapshotStore(cfg, stores, server, remote)
	if err != nil {
		return err
	}

	if snapshot == "latest" {
		// Only the chosen store: --remote must not quietly pick a newer
		// local snapshot.
		info, ok, err := (&backup.Stores{Local: store}).NewestComplete(cmd.Context(), server)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("no complete snapshot for %s in %s", server, store.Where())
		}
		snapshot = info.ID
	}

	if stdout {
		return streamRestore(cmd, cfg, store, server, snapshot, only[0])
	}

	fmt.Printf("Restoring %s/%s from %s into %s\n", server, snapshot, store.Where(), to)
	res, err := (&backup.Restorer{Cfg: cfg, Store: store}).Restore(cmd.Context(), server, snapshot, to, only)
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	restored := 0
	for _, a := range res.Artifacts {
		if a.Err != nil {
			fmt.Fprintf(w, "  FAIL\t%s\t%s\t%v\n", a.Entry.ID, backup.HumanBytes(a.Entry.Size), a.Err)
			continue
		}
		restored++
		fmt.Fprintf(w, "  OK\t%s\t%s\t%s\n", a.Entry.ID, backup.HumanBytes(a.Entry.Size), a.Path)
	}
	if err := w.Flush(); err != nil {
		return err
	}

	fmt.Printf("\nRestored %d of %d artifact(s).", restored, len(res.Artifacts))
	if restored > 0 {
		fmt.Print(" The files are not encrypted: delete them when done.")
	}
	fmt.Println()
	if restored > 0 {
		fmt.Println("\nTo put them back, copy them to the server and run there with admin rights:")
		for _, a := range res.Artifacts {
			if a.Err == nil {
				fmt.Println("  " + putBackCommand(a))
			}
		}
	}
	if !res.OK() {
		return fmt.Errorf("restore failed: %d of %d artifact(s) restored", restored, len(res.Artifacts))
	}
	return nil
}

// streamRestore writes one artifact to stdout. Every message goes to stderr
// so nothing mixes into the data.
func streamRestore(cmd *cobra.Command, cfg *config.Config, store backup.Store, server, snapshot, id string) error {
	errw := cmd.ErrOrStderr()
	fmt.Fprintf(errw, "Streaming %s from %s/%s in %s\n", id, server, snapshot, store.Where())
	out := &countingWriter{w: cmd.OutOrStdout()}
	entry, err := (&backup.Restorer{Cfg: cfg, Store: store}).Stream(cmd.Context(), server, snapshot, id, out)
	switch {
	case err != nil && out.n > 0:
		return fmt.Errorf("restore failed: %s: %w (%s were already sent)", id, err, backup.HumanBytes(out.n))
	case err != nil && entry.ID != "":
		return fmt.Errorf("restore failed: %s: %w (nothing was sent)", id, err)
	case err != nil:
		return err
	}
	fmt.Fprintf(errw, "Streamed %s (%s stored), checked OK\n", id, backup.HumanBytes(entry.Size))
	return nil
}

// countingWriter counts what passed through, to tell whether a failed stream
// already sent data.
type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// putBackCommand is the command that puts one restored artifact back on its
// server. The database name is left to the reader: restoring over a live
// database should be a deliberate choice. A files artifact was made with
// tar -C <parent> <base>, so it unpacks into the parent folder.
func putBackCommand(a backup.RestoredArtifact) string {
	file := filepath.Base(a.Path)
	if rest, ok := strings.CutPrefix(a.Entry.ID, "files/"); ok {
		return "sudo tar -xpf " + shellQuote(file) + " -C " + shellQuote(path.Dir("/"+rest))
	}
	return "pg_restore -d <database> " + shellQuote(file)
}
