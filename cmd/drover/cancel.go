package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/martindekov/drover/internal/cancel"
	"github.com/martindekov/drover/internal/discover"
)

// newCancelCmd builds "drover cancel <chain>".
func newCancelCmd(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <chain>",
		Short: "Cancel a chain: close its open PRs, delete its branches, never start it again",
		Long: `Stops the chain with the given ID (see "drover status"):

  * closes every open Drover PR of the chain with an explanatory comment,
  * deletes their Drover branches (never any other branch),
  * tags the origin commit drover-cancelled/<chain>, which is how the cancel is
    remembered in GitHub. A cancelled chain disappears from "drover status", is
    never started or continued, and "drover release" refuses it.

Merged PRs are left alone: a merge is not undone. A chain that has not started
(no PR yet) is cancelled by the tag alone. Running it again is safe and
finishes an interrupted cancel. To release a cancelled commit again, delete the
tag. With --dry-run it only prints what it would do.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			client, err := connect(cmd.Context(), opts)
			if err != nil {
				return &exitError{code: exitFailure, msg: "drover cancel: " + err.Error()}
			}
			observed, err := discover.Discover(cmd.Context(), client, discover.Options{})
			if err != nil {
				return &exitError{code: exitFailure, msg: "drover cancel: " + err.Error()}
			}
			report, err := cancel.Chain(cmd.Context(), client, observed, arguments[0], opts.dryRun)
			out := cmd.OutOrStdout()
			if report.Origin != "" {
				fmt.Fprintf(out, "Chain %s (%s)\n", report.Chain, report.Origin)
			}
			for _, step := range report.Steps {
				fmt.Fprintf(out, "  %s\n", step)
			}
			if err != nil {
				return &exitError{code: exitFailure, msg: "drover cancel: " + err.Error()}
			}
			return nil
		},
	}
}
