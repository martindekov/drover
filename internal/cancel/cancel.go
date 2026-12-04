// Package cancel stops a chain: it closes the chain's open PRs with a comment,
// deletes their Drover branches and tags the origin commit so the chain is
// never started or continued again. Merged PRs are left alone (a merge is not
// undone). Everything is recorded in GitHub, so cancelling twice is safe and
// finishes an interrupted cancel.
package cancel

import (
	"context"
	"fmt"
	"strings"

	"github.com/martindekov/drover/internal/discover"
	"github.com/martindekov/drover/internal/gh"
)

// Report says what a cancel did, or with DryRun what it would do.
type Report struct {
	Chain  string
	Origin string // "org/repo@sha"
	// Steps are human-readable lines, in the order they happened.
	Steps []string
	// AlreadyCancelled is set when the chain carried the cancel tag before.
	AlreadyCancelled bool
}

// Chain cancels the chain with the given ID. The chain is found through its
// Drover PRs (their markers name the origin) or, for a chain that has not
// started, through the release events in observed.
func Chain(ctx context.Context, client gh.Client, observed *discover.Observed, chain string, dryRun bool) (Report, error) {
	report := Report{Chain: chain, AlreadyCancelled: observed.Cancelled[chain]}
	var prs []discover.DroverPR
	for _, pr := range observed.PRs {
		if pr.Marker != nil && pr.Marker.Chain == chain {
			prs = append(prs, pr)
		}
	}
	originRepo, originSHA := "", ""
	switch {
	case len(prs) > 0:
		originRepo, originSHA = prs[0].Marker.OriginRepoSHA()
	default:
		for _, event := range observed.Events {
			if event.ChainID == chain {
				originRepo, originSHA = event.Repo, event.SHA
			}
		}
	}
	if originRepo == "" {
		if report.AlreadyCancelled {
			report.Steps = append(report.Steps, "already cancelled, nothing left to do")
			return report, nil
		}
		return report, fmt.Errorf("no chain %s: no Drover PR carries it and no release event has it (see drover status)", chain)
	}
	report.Origin = originRepo + "@" + originSHA

	for _, pr := range prs {
		if err := cancelPR(ctx, client, pr, chain, dryRun, &report); err != nil {
			return report, err
		}
	}

	switch {
	case report.AlreadyCancelled:
		report.Steps = append(report.Steps, "origin already tagged")
	case dryRun:
		report.Steps = append(report.Steps, fmt.Sprintf("would tag %s with %s%s", report.Origin, discover.CancelledTagPrefix, chain))
	default:
		if err := client.CreateTag(ctx, originRepo, discover.CancelledTagPrefix+chain, originSHA); err != nil {
			return report, err
		}
		report.Steps = append(report.Steps, fmt.Sprintf("tagged %s with %s%s", report.Origin, discover.CancelledTagPrefix, chain))
	}
	return report, nil
}

// cancelPR closes one PR and deletes its branch, and reports what happened.
func cancelPR(ctx context.Context, client gh.Client, pr discover.DroverPR, chain string, dryRun bool, report *Report) error {
	name := fmt.Sprintf("%s#%d", pr.Repo, pr.Number)
	switch {
	case pr.Merged:
		report.Steps = append(report.Steps, name+" is merged, left as it is (a merge is not undone)")
		return nil
	case pr.State == "open":
		if dryRun {
			report.Steps = append(report.Steps, "would close "+name)
			break
		}
		comment := "Cancelled with `drover cancel " + chain + "`. Closing without merging and deleting the branch; the chain will not continue."
		if err := client.ClosePR(ctx, pr.Repo, pr.Number, comment); err != nil {
			return err
		}
		report.Steps = append(report.Steps, "closed "+name)
	default:
		report.Steps = append(report.Steps, name+" is already closed")
	}

	// Only ever delete a branch Drover made.
	if !strings.HasPrefix(pr.Head, "drover/") {
		return nil
	}
	if dryRun {
		report.Steps = append(report.Steps, "would delete branch "+pr.Head+" of "+pr.Repo)
		return nil
	}
	if err := client.DeleteBranch(ctx, pr.Repo, pr.Head); err != nil {
		return err
	}
	report.Steps = append(report.Steps, "deleted branch "+pr.Head+" of "+pr.Repo)
	return nil
}
