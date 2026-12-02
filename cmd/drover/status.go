package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/martindekov/drover/internal/discover"
)

// newStatusCmd builds "drover status": a read-only chain view.
func newStatusCmd(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Print the chain view (read-only)",
		Long: `Discovers the enrolled repositories, release events and in-flight Drover PRs,
and prints where each chain stands. It changes nothing.

Use --owner to pick the GitHub users or organisations to search, or --fixture
<dir> to run against a directory of mock repositories (for example e2e/).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := connect(cmd.Context(), opts)
			if err != nil {
				return &exitError{code: exitFailure, msg: "drover status: " + err.Error()}
			}
			observed, err := discover.Discover(cmd.Context(), client, discover.Options{})
			if err != nil {
				return &exitError{code: exitFailure, msg: "drover status: " + err.Error()}
			}
			writeStatus(cmd.OutOrStdout(), observed)
			return nil
		},
	}
}

// writeStatus prints the read-only chain view of the snapshot: enrolled
// repositories, one block per chain with its hops, and anything ambiguous.
// Output is deterministic.
func writeStatus(out io.Writer, observed *discover.Observed) {
	fmt.Fprintf(out, "Repositories (%d enrolled)\n", len(observed.Repos))
	for _, name := range observed.RepoNames() {
		state := observed.Repos[name]
		if state.Problem != "" {
			fmt.Fprintf(out, "  %-24s PROBLEM: %s\n", name, firstLine(state.Problem))
			continue
		}
		fmt.Fprintf(out, "  %-24s ok\n", name)
	}

	fmt.Fprintf(out, "\nChains (%d release events)\n", len(observed.Events))
	for _, event := range observed.Events {
		progress := "not started"
		if observed.ChainStarted(event.ChainID) {
			progress = "started"
		}
		fmt.Fprintf(out, "  %s  %s/%s@%s  %s (%s)\n", event.ChainID, event.Repo, event.Component,
			short(event.SHA), event.MergedAt.Format("2006-01-02"), progress)
		for _, hop := range observed.Hops(event) {
			fmt.Fprintf(out, "      -> %-28s %s\n", hopTarget(hop), hopDetail(hop))
		}
	}

	var problems []string
	for _, pr := range observed.PRs {
		if pr.Problem != nil {
			problems = append(problems, fmt.Sprintf("  %s#%d: %v", pr.Repo, pr.Number, pr.Problem))
		}
	}
	if len(problems) > 0 {
		fmt.Fprintf(out, "\nAmbiguous (flagged, never guessed)\n%s\n", strings.Join(problems, "\n"))
	}
	if len(observed.Notes) > 0 {
		fmt.Fprintf(out, "\nNotes\n")
		for _, note := range observed.Notes {
			fmt.Fprintf(out, "  %s\n", note)
		}
	}
}

// hopTarget is "repo@branch", or just "repo" for a broken edge.
func hopTarget(hop discover.Hop) string {
	if hop.Branch == "" {
		return hop.Repo
	}
	return hop.Repo + "@" + hop.Branch
}

// hopDetail is the status plus the PR number or the reason it is broken.
func hopDetail(hop discover.Hop) string {
	switch {
	case hop.PR != nil:
		return fmt.Sprintf("%s #%d", hop.Status(), hop.PR.Number)
	case !hop.Edge.Allowed:
		return hop.Status() + ": " + hop.Edge.Reason
	default:
		return hop.Status()
	}
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
