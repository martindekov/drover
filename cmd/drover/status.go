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
	var show []string
	cmd := &cobra.Command{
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
			revealed, err := parseShow(show)
			if err != nil {
				return &exitError{code: exitUsage, msg: "drover status: " + err.Error()}
			}
			writeStatus(cmd.OutOrStdout(), observed, revealed)
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&show, "show", nil, "also show hops in these states, comma separated: merged, closed (hidden by default)")
	return cmd
}

// writeStatus prints the read-only chain view of the snapshot: enrolled
// repositories, one block per chain with its hops, and anything ambiguous.
// Output is deterministic.
func writeStatus(out io.Writer, observed *discover.Observed, revealed map[string]bool) {
	fmt.Fprintf(out, "Repositories (%d enrolled)\n", len(observed.Repos))
	for _, name := range observed.RepoNames() {
		state := observed.Repos[name]
		if state.Problem != "" {
			fmt.Fprintf(out, "  %-24s PROBLEM: %s\n", name, firstLine(state.Problem))
			continue
		}
		fmt.Fprintf(out, "  %-24s ok\n", name)
	}

	// Finished hops (merged, or closed by a human) are hidden unless asked for;
	// a chain with nothing left to show is hidden whole.
	type shownChain struct {
		event  discover.Event
		hops   []discover.Hop
		hidden int
	}
	var chains []shownChain
	for _, event := range observed.Events {
		chain := shownChain{event: event}
		hops := observed.Hops(event)
		for _, hop := range hops {
			if hidesByDefault(hop) && !revealed[hop.Status()] {
				chain.hidden++
				continue
			}
			chain.hops = append(chain.hops, hop)
		}
		if len(chain.hops) > 0 || len(hops) == 0 {
			chains = append(chains, chain)
		}
	}

	fmt.Fprintf(out, "\nChains (%d)\n", len(chains))
	for _, chain := range chains {
		progress := "not started"
		if observed.ChainStarted(chain.event.ChainID) {
			progress = "started"
		}
		fmt.Fprintf(out, "  %s  %s/%s@%s  %s (%s)\n", chain.event.ChainID, chain.event.Repo, chain.event.Component,
			short(chain.event.SHA), chain.event.MergedAt.Format("2006-01-02"), progress)
		for _, hop := range chain.hops {
			fmt.Fprintf(out, "      -> %-28s %s\n", hopTarget(hop), hopDetail(hop))
		}
		if chain.hidden > 0 {
			fmt.Fprintf(out, "      (%d merged or closed hop(s) hidden)\n", chain.hidden)
		}
	}
	if hidden := len(observed.Events) - len(chains); hidden > 0 {
		fmt.Fprintf(out, "\n%d finished chain(s) hidden (--show merged,closed shows them)\n", hidden)
	}
	if len(observed.Cancelled) > 0 {
		fmt.Fprintf(out, "\n%d cancelled chain(s) hidden (tags %s*)\n", len(observed.Cancelled), discover.CancelledTagPrefix)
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

// hidesByDefault is true for a hop that is over: merged, or closed by a human.
func hidesByDefault(hop discover.Hop) bool {
	return hop.Status() == discover.HopMerged || hop.Status() == discover.HopClosed
}

// parseShow turns the values of --show into the set of hop states to reveal.
func parseShow(values []string) (map[string]bool, error) {
	revealed := map[string]bool{}
	for _, value := range values {
		switch value {
		case discover.HopMerged, discover.HopClosed:
			revealed[value] = true
		default:
			return nil, fmt.Errorf("--show %q: only merged and closed can be shown", value)
		}
	}
	return revealed, nil
}
