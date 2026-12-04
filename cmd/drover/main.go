// Command drover is a stateless release-propagation CLI.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// Exit codes: 0 success, 1 the command ran and reported a failure, 2 usage
// error or not implemented.
const (
	exitFailure = 1
	exitUsage   = 2
)

// exitError makes a command exit with a specific code. An empty message means
// the command already printed its own output.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

// globalOpts holds the flags shared by every command.
type globalOpts struct {
	dryRun   bool
	config   string
	owners   []string // GitHub users or organisations to search
	fixture  string   // directory of mock repositories, for offline runs
	scenario string   // GitHub activity file for --fixture (default <fixture>/fixture.yaml)
}

// newRootCmd builds a fresh command tree, so tests never share state.
func newRootCmd() *cobra.Command {
	var opts globalOpts
	root := &cobra.Command{
		Use:           "drover",
		Short:         "Stateless release propagation across repositories",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_ = cmd.Help()
			return &exitError{code: exitUsage}
		},
	}
	root.PersistentFlags().BoolVar(&opts.dryRun, "dry-run", false, "compute changes without pushing or opening PRs")
	root.PersistentFlags().StringVar(&opts.config, "config", "", "path to the configuration file")

	root.PersistentFlags().StringSliceVar(&opts.owners, "owner", nil, "GitHub user or organisation to search (repeatable)")
	root.PersistentFlags().StringVar(&opts.fixture, "fixture", "", "directory of mock repositories to use instead of GitHub")

	root.PersistentFlags().StringVar(&opts.scenario, "scenario", "", "activity file used with --fixture (default <fixture>/fixture.yaml)")

	root.AddCommand(
		newReconcileCmd(&opts),
		newReleaseCmd(&opts),
		newCancelCmd(&opts),
		newStatusCmd(&opts),
		newContractCmd(),
	)
	return root
}

// run executes the command line and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	root := newRootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	cmd, err := root.ExecuteC()
	if err == nil {
		return 0
	}
	var ee *exitError
	if errors.As(err, &ee) {
		if ee.msg != "" {
			fmt.Fprintln(stderr, ee.msg)
		}
		return ee.code
	}
	// Anything else is a cobra usage error: unknown command or flag, wrong
	// number of arguments.
	fmt.Fprintf(stderr, "drover: %v\n\n%s", err, cmd.UsageString())
	return exitUsage
}
