package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/kushal1o1/bunker/internal/backup"
	"github.com/spf13/cobra"
)

func newBackupRestoreCmd() *cobra.Command {
	var (
		to     string
		only   []string
		remote bool
	)
	cmd := &cobra.Command{
		Use:   "restore <server> <snapshot|latest> --to <dir>",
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

"latest" is the newest complete snapshot. Reads local storage, or S3 when it
is the only store. With both, --remote reads the S3 copy. Servers with
agent: true are always read from S3.`,
		Example: `  # everything from the newest snapshot
  bunker backup restore my-vps latest --to ./restore

  # one database from a given snapshot
  bunker backup list my-vps
  bunker backup restore my-vps 2026-10-17T09-12-03 --to ./restore --only postgres/shop_db

  # the S3 copy instead of the local one
  bunker backup restore my-vps latest --to ./restore --remote`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRestore(cmd, args[0], args[1], to, only, remote)
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "folder to restore into; must not exist or be empty (required)")
	cmd.Flags().StringArrayVar(&only, "only", nil, "restore only this artifact ID, for example postgres/shop_db (repeatable)")
	cmd.Flags().BoolVar(&remote, "remote", false, "restore the copy in s3 (when storage has both)")
	_ = cmd.MarkFlagRequired("to")
	return cmd
}

func runRestore(cmd *cobra.Command, server, snapshot, to string, only []string, remote bool) error {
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
