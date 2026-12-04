package discover

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/martindekov/drover/internal/contract"
	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/marker"
)

// Event is a change in a source repository that counts as a release of one
// of its components.
type Event struct {
	Repo      string // "org/repo"
	Component string
	Branch    string
	SHA       string // origin sha
	PR        int    // the merged PR (merge trigger)
	Title     string
	MergedAt  time.Time
	// ChainID is marker.ChainID(Repo, Component, SHA).
	ChainID string
	// Base is the origin the change is measured from, set for a dispatched
	// release (the range Base..SHA is what changed). Empty for a merge event.
	Base string
}

// findEvents lists release events for every releasing component of a repo.
// Only the merge trigger is implemented; tag and release are noted and skipped.
func findEvents(ctx context.Context, client gh.Client, state *RepoState, limit int) ([]Event, []string, error) {
	var events []Event
	var notes []string
	for _, component := range state.Release.Components {
		if len(component.Targets) == 0 {
			continue // terminal component: releases nothing
		}
		if component.Trigger != contract.TriggerMerge {
			notes = append(notes, fmt.Sprintf("%s/%s: trigger %q is not implemented yet, skipped",
				state.Repo.Name, component.Name, component.Trigger))
			continue
		}
		for _, branch := range component.Branches {
			prs, err := client.ListMergedPRs(ctx, state.Repo.Name, branch, limit)
			if err != nil {
				return nil, nil, fmt.Errorf("list merged PRs of %s@%s: %w", state.Repo.Name, branch, err)
			}
			for _, pr := range prs {
				if !slices.ContainsFunc(pr.Files, component.MatchesPath) {
					continue
				}
				events = append(events, Event{
					Repo: state.Repo.Name, Component: component.Name, Branch: branch,
					SHA: pr.MergeSHA, PR: pr.Number, Title: pr.Title, MergedAt: pr.MergedAt,
					ChainID: marker.ChainID(state.Repo.Name, component.Name, pr.MergeSHA),
				})
			}
		}
	}
	return events, notes, nil
}
