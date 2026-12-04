package main

import (
	"fmt"
	"io"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/martindekov/drover/internal/discover"
	"github.com/martindekov/drover/internal/reconcile"
)

// newReleaseCmd builds "drover release <repo>@<ref>": the deliberate release.
// A human names the commit that counts as released, and Drover opens the PRs
// for the repositories that adopt it (DESIGN.md Section 15).
func newReleaseCmd(opts *globalOpts) *cobra.Command {
	var (
		request    discover.ReleaseRequest
		runnerOpts runnerOptions
	)
	cmd := &cobra.Command{
		Use:   "release <repo>@<ref>",
		Short: "Release a commit of a repository into the repositories that adopt it",
		Long: `Treats the named commit of a source repository as a release of one of its
components and runs that chain: for every repository and branch that adopts the
component, it clones the target, runs the runbook preconditions, lets the
runner edit, runs the gates (healing with the runner when they fail), and only
then pushes a branch and opens the PR. Nothing leaves the machine until the
gates pass.

The runner is given the change since the previous release (the range
base..<ref>) and the checkout at <ref>. The base defaults to the origin of the
latest Drover PR for the component; the first release needs --base.

Merging the PRs is your consent to continue. Run the same command again after
merging: it finds what your merged PRs caused downstream (the next repository's
own release merge, and so on) and opens the PRs for the next hop. You name your
original commit; Drover follows the chain from there. Running it with nothing
new to do changes nothing.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			var found bool
			if request.Repo, request.Ref, found = strings.Cut(arguments[0], "@"); !found || request.Repo == "" || request.Ref == "" {
				return &exitError{code: exitUsage, msg: "drover release: expected <owner/repo>@<sha>, got " + arguments[0]}
			}
			client, err := connect(ctx, opts)
			if err != nil {
				return &exitError{code: exitFailure, msg: "drover release: " + err.Error()}
			}
			executor, err := newExecutor(client, opts, runnerOpts)
			if err != nil {
				return &exitError{code: exitUsage, msg: "drover release: " + err.Error()}
			}
			observed, err := discover.Discover(ctx, client, discover.Options{})
			if err != nil {
				return &exitError{code: exitFailure, msg: "drover release: " + err.Error()}
			}
			event, err := discover.ReleaseEvent(ctx, client, observed, request)
			if err != nil {
				return &exitError{code: exitFailure, msg: "drover release: " + err.Error()}
			}
			// Follow the chain: the events its merged PRs caused downstream
			// (repo-b's release merge, and so on) are part of this release.
			descendants := reconcile.Descendants(observed, event.ChainID)
			observed.Events = append([]discover.Event{event}, descendants...)

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Release %s/%s at %s (%s), changes since %s, chain %s\n",
				event.Repo, event.Component, event.SHA[:min(len(event.SHA), 7)], event.Title, event.Base[:min(len(event.Base), 7)], event.ChainID)
			for _, descendant := range descendants {
				fmt.Fprintf(out, "  continues with %s/%s at %s (merged #%d), chain %s\n",
					descendant.Repo, descendant.Component, descendant.SHA[:min(len(descendant.SHA), 7)], descendant.PR, descendant.ChainID)
			}
			actions := reconcile.Reconcile(observed, reconcile.Config{})
			if actions = foldSettled(out, actions); len(actions) == 0 {
				return nil
			}
			if err := execute(ctx, executor, actions, out); err != nil {
				return &exitError{code: exitFailure, msg: "drover release: " + err.Error()}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&request.Component, "component", "", "component to release (needed when the repository releases several)")
	cmd.Flags().StringVar(&request.Branch, "branch", "", "source branch of the release (default: the component's first branch)")
	cmd.Flags().StringVar(&request.Base, "base", "", "measure the change from this commit (default: the origin of the previous release)")
	runnerOpts.addFlags(cmd)
	return cmd
}

// foldSettled drops the hops that are merged or closed from the plan and says
// so in one line, so a finished chain does not list the same noops every run.
func foldSettled(out io.Writer, actions []reconcile.Action) []reconcile.Action {
	settled := 0
	remaining := slices.DeleteFunc(slices.Clone(actions), func(action reconcile.Action) bool {
		if action.Settled {
			settled++
		}
		return action.Settled
	})
	switch {
	case settled > 0 && len(remaining) == 0:
		fmt.Fprintf(out, "Nothing left to do: all %d hops are merged or closed.\n", settled)
	case settled > 0:
		fmt.Fprintf(out, "%d hop(s) already merged or closed.\n", settled)
	}
	return remaining
}
