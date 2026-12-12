package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/kushal1o1/bunker/internal/agekey"
	"github.com/kushal1o1/bunker/internal/backup"
	"github.com/kushal1o1/bunker/internal/config"
	"github.com/kushal1o1/bunker/internal/pathexp"
	"github.com/spf13/cobra"
)

func newKeygenCmd() *cobra.Command {
	var force, public, rotate bool
	cmd := &cobra.Command{
		Use:   "keygen",
		Short: "generate an age encryption identity",
		Long: `Create the post-quantum age keypair that encrypts every backup, at
encryption.identity from bunker.yaml (0600). Refuses to overwrite an
existing identity. Without a bunker.yaml it uses the default path,
~/.config/bunker/key.txt, so the key can be made before the config.

--rotate adds a new post-quantum key at the top of the file and keeps the
older keys below it: new backups use the new key, and older snapshots still
verify. Use it to move from a classic key to a post-quantum one.

--public prints the public key of the newest key, for encryption.recipient.

--force replaces the whole file, and every snapshot made with the old keys
becomes undecryptable.`,
		Example: `  # first-time setup
  bunker keygen

  # print the public key, for encryption.recipient on a backup machine
  bunker keygen --public

  # switch to a new key, keeping the old one for older snapshots
  bunker keygen --rotate

  # throw the old key away (old snapshots can no longer be decrypted)
  bunker keygen --force`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := keygenPath(cmd)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			switch {
			case public:
				pub, err := backup.FindIdentity(path)
				if err != nil {
					return err
				}
				fmt.Fprintln(out, pub)
				return nil
			case force:
				return forceGenerate(out, path)
			case rotate:
				pub, kept, err := backup.RotateIdentity(path)
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "added a new post-quantum key at the top of %s\n", path)
				fmt.Fprintf(out, "kept %d older key(s), so older snapshots still verify\n", kept)
				fmt.Fprintf(out, "public key: %s\n", pub)
				fmt.Fprintln(out, "\nNew backups from this machine use the new key. Agents keep using the old one")
				fmt.Fprintln(out, "until you put this public key in encryption.recipient of each agent.yaml,")
				fmt.Fprintln(out, "and in bunker.yaml if encryption.recipient is set there.")
				return nil
			}
			pub, err := backup.GenerateIdentity(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "generated age identity at %s\n", path)
			fmt.Fprintf(out, "public key: %s\n", pub)
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "overwrite an existing identity")
	cmd.Flags().BoolVar(&public, "public", false, "print the public key of the existing identity")
	cmd.Flags().BoolVar(&rotate, "rotate", false, "add a new post-quantum key, keeping the older keys")
	cmd.MarkFlagsMutuallyExclusive("force", "public", "rotate")
	return cmd
}

// keygenPath is encryption.identity from the config. When there is no config
// file and -c was not given, it is the default path instead, with a note on
// stderr: the key is usually made before bunker.yaml is written.
func keygenPath(cmd *cobra.Command) (string, error) {
	cfg, err := loadConfig()
	if err == nil {
		return pathexp.Expand(cfg.Encryption.Identity), nil
	}
	if f := cmd.Flag("config"); f != nil && !f.Changed && errors.Is(err, fs.ErrNotExist) {
		path := pathexp.Expand(config.DefaultIdentity)
		fmt.Fprintf(cmd.ErrOrStderr(), "no %s here, using the default key path\n", configPath)
		return path, nil
	}
	return "", err
}

// forceGenerate replaces the identity at path, or creates it if there is
// none. A file that exists but cannot be parsed is replaced too: that is the
// case --force exists for.
func forceGenerate(out io.Writer, path string) error {
	_, statErr := os.Stat(path)
	existed := statErr == nil
	oldPub, oldErr := backup.FindIdentity(path)

	pub, err := backup.ReplaceIdentity(path)
	if err != nil {
		return err
	}
	if !existed {
		fmt.Fprintf(out, "generated age identity at %s\n", path)
		fmt.Fprintf(out, "public key: %s\n", pub)
		return nil
	}
	fmt.Fprintf(out, "replaced age identity at %s\n", path)
	fmt.Fprintf(out, "public key: %s\n", pub)
	if oldErr != nil {
		fmt.Fprintln(out, "old public key: unknown (the old file could not be read)")
	} else {
		fmt.Fprintf(out, "old public key: %s (snapshots made with it need the old key to verify)\n", agekey.Short(oldPub))
	}
	return nil
}
