package cli

import (
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/kushal1o1/bunker/internal/agent"
	"github.com/kushal1o1/bunker/internal/config"
	"github.com/kushal1o1/bunker/internal/configcheck"
	"github.com/spf13/cobra"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "check config files",
	}
	cmd.AddCommand(newConfigCheckCmd())
	return cmd
}

func newConfigCheckCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "check [file]",
		Short: "check bunker.yaml or agent.yaml offline",
		Long: `Check a config file without connecting anywhere: the YAML and its rules,
then the files it points to on this machine. Works on bunker.yaml and on
agent.yaml; a file with a top-level agent: block is an agent.yaml.

For bunker.yaml: the age key file (exists, parses, mode 0600), that
encryption.recipient matches a key in it, the storage folder, that S3
credentials are set, and for every SSH server its private key and its entry
in known_hosts.

For agent.yaml: the YAML and its rules, and the kind of key it encrypts to.
Databases, paths and S3 can only be tested on the server: bunker agent check.

Never connects over SSH or to S3 and never writes. Exits 1 if any check
fails; warnings do not fail. Without a file, checks the -c config.`,
		Example: `  # the bunker.yaml in use
  bunker config check

  # an agent.yaml, before copying it to the server
  bunker config check agent.yaml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := configPath
			if len(args) == 1 {
				path = args[0]
			}
			return runConfigCheck(cmd.OutOrStdout(), path)
		},
	}
}

func runConfigCheck(out io.Writer, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	isAgent := configcheck.IsAgentFile(data)
	kind := "bunker.yaml"
	if isAgent {
		kind = "agent.yaml"
	}
	fmt.Fprintf(out, "Checking %s (%s)\n\n", path, kind)

	var results []configcheck.Result
	if isAgent {
		cfg, err := agent.Load(path)
		if err != nil {
			results = []configcheck.Result{{Level: agent.Fail, Name: "yaml", Detail: oneLine(err)}}
		} else {
			results = configcheck.Agent(cfg)
		}
	} else {
		cfg, err := config.Load(path)
		if err != nil {
			results = []configcheck.Result{{Level: agent.Fail, Name: "yaml", Detail: oneLine(err)}}
		} else {
			results = configcheck.Bunker(cfg)
		}
	}

	failed, err := printChecks(out, results)
	if err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed", failed)
	}
	fmt.Fprintln(out, "All checks passed.")
	if isAgent {
		fmt.Fprintln(out, "On the server, also run: bunker agent check (databases, paths and S3)")
	}
	return nil
}

// printChecks writes one aligned line per result and a blank line after,
// and returns how many failed. agent check and config check share it.
func printChecks(out io.Writer, results []agent.CheckResult) (failed int, err error) {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	for _, r := range results {
		if r.Level == agent.Fail {
			failed++
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\n", r.Level, r.Name, r.Detail)
	}
	if err := w.Flush(); err != nil {
		return failed, err
	}
	fmt.Fprintln(out)
	return failed, nil
}
