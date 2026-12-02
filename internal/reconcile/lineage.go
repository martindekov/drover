package reconcile

import (
	"github.com/martindekov/drover/internal/discover"
)

// lineage is everything a chain descends from: the repositories where its
// ancestors originated and the repo@branch targets they already touched.
// A hop into any of them would close a cycle (DESIGN.md Section 4).
type lineage struct {
	origins map[string]bool // repositories where an ancestor chain started
	touched map[string]bool // "repo@branch" an ancestor chain opened a PR against
}

func (ancestors lineage) cycles(repo, branch string) bool {
	return ancestors.origins[repo] || ancestors.touched[repo+"@"+branch]
}

// lineageOf computes the lineage of the chain started by event. When the
// event is the merge of a Drover PR, that PR's chain is the parent, and the
// parent's own includes are followed recursively. An event that is not a
// Drover PR merge (a human change) has no ancestors. It also returns the
// parent chain IDs, which become the new chain's includes.
func lineageOf(observed *discover.Observed, event discover.Event) (ancestors lineage, includes []string) {
	ancestors = lineage{origins: map[string]bool{}, touched: map[string]bool{}}

	var queue []string
	for _, pr := range observed.PRs {
		if pr.Marker != nil && pr.Merged && pr.Repo == event.Repo && pr.Number == event.PR {
			includes = append(includes, pr.Marker.Chain)
			queue = append(queue, pr.Marker.Chain)
		}
	}

	visited := map[string]bool{}
	for len(queue) > 0 {
		chain := queue[0]
		queue = queue[1:]
		if visited[chain] {
			continue
		}
		visited[chain] = true
		for _, pr := range observed.PRs {
			if pr.Marker == nil || pr.Marker.Chain != chain {
				continue
			}
			originRepo, _ := pr.Marker.OriginRepoSHA()
			ancestors.origins[originRepo] = true
			ancestors.touched[pr.Marker.Hop] = true
			queue = append(queue, pr.Marker.Includes...)
		}
	}
	return ancestors, includes
}
