package reconcile

import (
	"github.com/martindekov/drover/internal/discover"
)

// sourceKey identifies one stream of release events: a component of a source
// repository on one branch. Events within a stream have a natural order (the
// order they merged), and "how far the chain got" is a position in it.
type sourceKey struct {
	repo, component, branch string
}

// startableChains returns the chain IDs allowed to open new hops, found by
// position in each stream rather than by comparing times with now:
//
//   - the cursor is the newest event whose chain has already started (any PR
//     carries its marker). It and every later event may open hops; earlier
//     events never do. A chain a human closed still counts as reached, so it
//     is not reopened.
//   - with no started chain at all (first adoption), only the newest event
//     may start, so history from before Drover joined is not replayed.
//
// Events before the cursor still have their existing PRs cared for (healing,
// escalation); they just cannot start anything new.
func startableChains(observed *discover.Observed) map[string]bool {
	streams := map[sourceKey][]discover.Event{}
	for _, event := range observed.Events { // oldest first
		key := sourceKey{event.Repo, event.Component, event.Branch}
		streams[key] = append(streams[key], event)
	}

	startable := map[string]bool{}
	for _, events := range streams {
		for _, event := range fromCursor(observed, events) {
			startable[event.ChainID] = true
		}
	}
	return startable
}

// fromCursor returns the events (oldest first) from the cursor onward, or just
// the newest event when no chain of the stream has started.
func fromCursor(observed *discover.Observed, events []discover.Event) []discover.Event {
	for position := len(events) - 1; position >= 0; position-- {
		if observed.ChainStarted(events[position].ChainID) {
			return events[position:]
		}
	}
	return events[len(events)-1:]
}
