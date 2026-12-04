package reconcile

import (
	"fmt"

	"github.com/martindekov/drover/internal/discover"
)

// Kind is the type of an Action.
type Kind string

const (
	// StartHop opens the PR for a hop that has none yet.
	StartHop Kind = "start-hop"
	// RegenerateHop rebuilds a drifted open PR from the current base tip.
	RegenerateHop Kind = "regenerate-hop"
	// MarkBlocked records that a hop must wait (queue rule); consumes no attempt.
	MarkBlocked Kind = "blocked"
	// Escalate labels a PR drover:needs-human and stops touching it.
	Escalate Kind = "escalate"
	// FlagAmbiguity reports a labelled PR whose marker cannot be trusted.
	FlagAmbiguity Kind = "flag-ambiguity"
	// Noop is a decision to do nothing, kept so the reason is visible.
	Noop Kind = "noop"
)

// NeedsHumanLabel is the label that stops Drover touching a PR.
const NeedsHumanLabel = "drover:needs-human"

// Action is one thing reconcile decided. Executing it is the hop and tracking
// milestones' job; reconcile only decides.
type Action struct {
	Kind Kind
	// Chain is the chain ID the action belongs to ("" for FlagAmbiguity).
	Chain string
	// Event is the origin of the chain (StartHop, RegenerateHop, MarkBlocked).
	Event *discover.Event
	// Repo and Branch name the target of the hop, or for FlagAmbiguity and
	// Escalate the repository of the PR.
	Repo, Branch string
	// PR is the existing PR number (RegenerateHop, Escalate, FlagAmbiguity).
	PR int
	// Attempt is the attempt number the resulting PR carries.
	Attempt int
	// Includes lists upstream chain IDs folded into a new chain (provenance).
	Includes []string
	// Reason says why, for humans and tests.
	Reason string
	// Settled marks a Noop whose PR is merged or closed: nothing will ever
	// happen to this hop again, so output may fold it away.
	Settled bool
}

// with returns a copy of the action with its kind and reason set.
func (action Action) with(kind Kind, reason string) Action {
	action.Kind, action.Reason = kind, reason
	return action
}

// String is a one-line description, stable for output and tests.
func (action Action) String() string {
	target := action.Repo
	if action.Branch != "" {
		target += "@" + action.Branch
	}
	chain := action.Chain
	if chain == "" {
		chain = "-"
	}
	line := fmt.Sprintf("%-15s %-12s %s", action.Kind, chain, target)
	if action.PR != 0 {
		line += fmt.Sprintf(" #%d", action.PR)
	}
	if action.Kind == StartHop || action.Kind == RegenerateHop {
		line += fmt.Sprintf(" attempt=%d", action.Attempt)
	}
	if action.Reason != "" {
		line += "  (" + action.Reason + ")"
	}
	return line
}
