package reconcile

import (
	"slices"

	"github.com/martindekov/drover/internal/discover"
)

// Descendants returns the release events that continue a chain, oldest first:
// events in other repositories that are the merge of one of the chain's Drover
// PRs, then the events that continue those, and so on. This is how a human who
// released one commit keeps referring to it by that chain: merging its PRs is
// the consent to go on, and the events they cause are found through the PR
// markers, with no state outside GitHub.
func Descendants(observed *discover.Observed, chain string) []discover.Event {
	members := map[string]bool{chain: true}
	for changed := true; changed; {
		changed = false
		for _, event := range observed.Events {
			if members[event.ChainID] {
				continue
			}
			for _, pr := range observed.PRs {
				mergedParent := pr.Marker != nil && pr.Merged && pr.Repo == event.Repo && pr.Number == event.PR
				if mergedParent && members[pr.Marker.Chain] {
					members[event.ChainID], changed = true, true
				}
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(observed.Events), func(event discover.Event) bool {
		return event.ChainID == chain || !members[event.ChainID]
	})
}
