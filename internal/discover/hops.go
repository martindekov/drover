package discover

import (
	"cmp"
	"slices"

	"github.com/martindekov/drover/internal/contract"
)

// Hop is one expected PR of a chain: the event's component into one branch of
// one target repository.
type Hop struct {
	Repo   string // target repository
	Branch string // target branch; empty for a broken edge
	// Edge is the consent verdict. When !Edge.Allowed the hop is a broken
	// edge: Repo is set, Branch is empty and no PR may be opened.
	Edge contract.Edge
	// PR is the Drover PR carrying this chain and hop, nil if none yet.
	PR *DroverPR
}

// Hop statuses shown by the chain view. Reconcile adds decision-based ones
// (blocked, needs-human) later; these come from observation alone.
const (
	HopPending    = "pending"     // no PR yet
	HopPROpen     = "pr-open"     // PR open
	HopMerged     = "merged"      // PR merged
	HopClosed     = "closed"      // PR closed without merging
	HopBrokenEdge = "broken-edge" // no consent; never acted on
)

// Status is the observed status of a hop.
func (hop Hop) Status() string {
	switch {
	case !hop.Edge.Allowed:
		return HopBrokenEdge
	case hop.PR == nil:
		return HopPending
	case hop.PR.Merged:
		return HopMerged
	case hop.PR.State == "open":
		return HopPROpen
	default:
		return HopClosed
	}
}

// Hops returns the hops the event expects, in target and branch order, each
// with the PR that already serves it. Edges without consent are returned as
// a single broken hop per target repository.
func (observed *Observed) Hops(event Event) []Hop {
	sourceRelease := observed.release(event.Repo)
	if sourceRelease == nil {
		return nil
	}
	component := sourceRelease.Component(event.Component)
	if component == nil {
		return nil
	}
	targets := append([]contract.Target(nil), component.Targets...)
	slices.SortFunc(targets, func(first, second contract.Target) int { return cmp.Compare(first.Repo, second.Repo) })

	var hops []Hop
	for _, target := range targets {
		edge := contract.Consent(event.Repo, sourceRelease, event.Component, target.Repo, observed.release(target.Repo))
		if !edge.Allowed {
			hops = append(hops, Hop{Repo: target.Repo, Edge: edge})
			continue
		}
		for _, branch := range edge.Branches {
			hops = append(hops, Hop{
				Repo: target.Repo, Branch: branch, Edge: edge,
				PR: observed.hopPR(event.ChainID, target.Repo, branch),
			})
		}
	}
	return hops
}

// ChainStarted reports whether any PR already carries the chain ID.
func (observed *Observed) ChainStarted(chainID string) bool {
	for _, pr := range observed.PRs {
		if pr.Marker != nil && pr.Marker.Chain == chainID {
			return true
		}
	}
	return false
}

func (observed *Observed) release(repo string) *contract.Release {
	if state := observed.Repos[repo]; state != nil {
		return state.Release
	}
	return nil
}

// hopPR finds the PR of a chain for a target repo and branch. If a retry left
// several, the newest (highest number) wins.
func (observed *Observed) hopPR(chain, repo, branch string) *DroverPR {
	var newest *DroverPR
	for i := range observed.PRs {
		pr := &observed.PRs[i] // a pointer into the slice, so callers see the shared PR
		if pr.Marker == nil || pr.Marker.Chain != chain {
			continue
		}
		if hopRepo, hopBranch := pr.Marker.HopRepoBranch(); hopRepo == repo && hopBranch == branch {
			if newest == nil || pr.Number > newest.Number {
				newest = pr
			}
		}
	}
	return newest
}
