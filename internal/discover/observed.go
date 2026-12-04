package discover

import (
	"maps"
	"slices"

	"github.com/martindekov/drover/internal/contract"
	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/marker"
)

// Observed is one consistent view of the world for a reconcile pass.
type Observed struct {
	// Repos holds every enrolled repository by name.
	Repos map[string]*RepoState
	// Events are release events, oldest first by merge time.
	Events []Event
	// Cancelled holds the chain IDs a human cancelled. Their events are left out
	// of Events: a cancelled chain is not shown and never starts or continues.
	Cancelled map[string]bool
	// PRs are every labelled Drover PR, with its marker decoded.
	PRs []DroverPR
	// Notes are things discovery skipped or could not do, for humans.
	Notes []string
}

// RepoNames returns the enrolled repository names in sorted order, for
// deterministic output.
func (observed *Observed) RepoNames() []string {
	return slices.Sorted(maps.Keys(observed.Repos))
}

// RepoState is an enrolled repository and its release contract.
type RepoState struct {
	Repo gh.Repo
	// Release is nil when the repository has no release.md or it is broken.
	Release *contract.Release
	// Problem explains a missing or unparsable release.md. A repository with a
	// Problem takes no part in edges (broken edge, never guessed).
	Problem string
}

// DroverPR is a labelled PR and what its marker says.
type DroverPR struct {
	gh.PR
	// Marker is nil when Problem is set.
	Marker *marker.Marker
	// Problem is the marker decode error: none, multiple, malformed or unknown
	// version. Reconcile flags these as ambiguity instead of guessing.
	Problem error
}

// newDroverPR decodes the marker of a labelled PR.
func newDroverPR(pr gh.PR) DroverPR {
	droverPR := DroverPR{PR: pr}
	droverPR.Marker, droverPR.Problem = marker.Decode(pr.Body)
	return droverPR
}
