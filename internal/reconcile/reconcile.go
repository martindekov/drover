// Package reconcile is the pure decision core: it turns an observed snapshot
// into a deterministic list of actions. It does no I/O and calls no model, so
// it is tested with fake state only (DESIGN.md Section 11 M3).
package reconcile

import (
	"fmt"
	"slices"

	"github.com/martindekov/drover/internal/contract"
	"github.com/martindekov/drover/internal/discover"
)

// DefaultMaxAttempts is the attempt cap when Config does not set one.
const DefaultMaxAttempts = 3

// Config tunes a reconcile pass.
type Config struct {
	// MaxAttempts caps heal attempts per PR. A runbook's max-attempts is read
	// by the hop code, which owns the runbook; this is the global default.
	//
	// Only repair work uses an attempt (fixing conflicts, failed gates or
	// checks), because attempts exist to bound AI spend. Mechanical updates,
	// such as a PR that is merely behind its base, do not.
	MaxAttempts int
}

// passState is what the decisions of one pass share.
type passState struct {
	observed *discover.Observed
	config   Config
	// startable holds the chains allowed to open new hops (see cursor.go).
	startable map[string]bool
	// planned remembers hops started earlier in this same pass, so the queue
	// rule also holds between two events that are both new.
	planned map[string]string // queue key -> chain ID
}

// Reconcile decides what to do. Order is deterministic: hops follow events
// oldest first and then the discover hop order, and ambiguity flags follow
// sorted by repository and PR number.
//
// "Blocked on a failing precondition" is not decided here: preconditions run
// commands, so the hop code evaluates them when it executes StartHop and
// reports the hop blocked without consuming an attempt. Reconcile blocks only
// on the queue rule.
func Reconcile(observed *discover.Observed, config Config) []Action {
	if config.MaxAttempts <= 0 {
		config.MaxAttempts = DefaultMaxAttempts
	}
	pass := &passState{
		observed: observed, config: config,
		startable: startableChains(observed), planned: map[string]string{},
	}

	var actions []Action
	for _, event := range observed.Events {
		ancestors, includes := lineageOf(observed, event)
		hops := observed.Hops(event)
		for _, hop := range hops {
			if hop.PR == nil && hop.Edge.Allowed && !pass.startable[event.ChainID] {
				continue // before the cursor: history, not new work
			}
			actions = append(actions, pass.decideHop(event, hop, hops, ancestors, includes))
		}
	}

	for _, pr := range observed.PRs {
		if pr.Problem != nil {
			actions = append(actions, Action{
				Kind: FlagAmbiguity, Repo: pr.Repo, PR: pr.Number, Reason: pr.Problem.Error(),
			})
		}
	}
	return actions
}

func (pass *passState) decideHop(event discover.Event, hop discover.Hop, siblings []discover.Hop, ancestors lineage, includes []string) Action {
	action := Action{Chain: event.ChainID, Event: &event, Repo: hop.Repo, Branch: hop.Branch}

	switch {
	case !hop.Edge.Allowed:
		return action.with(Noop, "broken edge: "+hop.Edge.Reason)
	case hop.PR != nil:
		return pass.decideExisting(action, hop)
	case ancestors.cycles(hop.Repo, hop.Branch):
		return action.with(Noop, "cycle: "+hop.Repo+"@"+hop.Branch+" is in the chain's ancestry")
	}

	if waitingFor := unmergedEarlierBranch(hop, siblings); waitingFor != "" {
		return action.with(MarkBlocked, "waiting for "+hop.Repo+"@"+waitingFor+" to merge first (sequence)")
	}
	if blockingChain, blocked := pass.blockedBy(event, hop); blocked {
		return action.with(MarkBlocked, "queued behind chain "+blockingChain)
	}
	pass.planned[queueKey(event, hop)] = event.ChainID
	action.Attempt, action.Includes = 1, includes
	return action.with(StartHop, "no PR for this chain and hop yet")
}

// decideExisting handles a hop that already has a PR.
func (pass *passState) decideExisting(action Action, hop discover.Hop) Action {
	action.PR = hop.PR.Number
	switch {
	case hop.PR.Merged:
		action.Settled = true
		return action.with(Noop, fmt.Sprintf("merged #%d", hop.PR.Number))
	case hop.PR.State != "open":
		action.Settled = true
		return action.with(Noop, "closed without merge; a human closed it, not reopening")
	case hop.PR.HumanEdited:
		return action.with(Noop, "a human pushed to the branch; hands off")
	case slices.Contains(hop.PR.Labels, NeedsHumanLabel):
		return action.with(Noop, "waiting on a human ("+NeedsHumanLabel+")")
	case hop.PR.Conflicted && hop.PR.Marker.Attempt >= pass.config.MaxAttempts:
		return action.with(Escalate, fmt.Sprintf("conflicts at attempt %d of %d",
			hop.PR.Marker.Attempt, pass.config.MaxAttempts))
	case hop.PR.Conflicted:
		action.Attempt = hop.PR.Marker.Attempt + 1 // repairing conflicts is repair work
		return action.with(RegenerateHop, "conflicts with its base; regenerate and repair, uses an attempt")
	case hop.PR.Behind:
		action.Attempt = hop.PR.Marker.Attempt // mechanical update, no attempt used
		return action.with(RegenerateHop, "base moved; update from the new base tip, no attempt used")
	}
	return action.with(Noop, "PR open and healthy")
}

// blockedBy applies the queue rule (DESIGN.md Section 4.1) for edges whose
// target uses block mode, the default: a hop is blocked while a different chain
// from the same source component has an open PR, or a hop planned earlier in
// this pass, against the same target repo and branch. It returns the chain ID
// that blocks. A target that asked for parallel mode is never blocked.
func (pass *passState) blockedBy(event discover.Event, hop discover.Hop) (chain string, blocked bool) {
	if hop.Edge.Mode == contract.ModeParallel {
		return "", false
	}
	if plannedChain, ok := pass.planned[queueKey(event, hop)]; ok && plannedChain != event.ChainID {
		return plannedChain, true
	}

	var blocking []string
	for _, pr := range pass.observed.PRs {
		if pr.Marker == nil || pr.State != "open" || pr.Marker.Chain == event.ChainID {
			continue
		}
		targetRepo, targetBranch := pr.Marker.HopRepoBranch()
		originRepo, _ := pr.Marker.OriginRepoSHA()
		sameQueue := targetRepo == hop.Repo && targetBranch == hop.Branch &&
			originRepo == event.Repo && pr.Marker.Component == event.Component
		if sameQueue {
			blocking = append(blocking, pr.Marker.Chain)
		}
	}
	if len(blocking) == 0 {
		return "", false
	}
	return slices.Min(blocking), true
}

// queueKey identifies one queue: a source component feeding one target branch.
func queueKey(event discover.Event, hop discover.Hop) string {
	return hop.Repo + "@" + hop.Branch + "#" + event.Repo + "#" + event.Component
}

// unmergedEarlierBranch applies the target's branch sequence (DESIGN.md Section
// 4.1): it returns the first branch listed before this hop's branch whose PR
// from the same chain is not merged yet (missing, open, or closed by a human),
// or "" when the hop may start. Branches the edge does not target, and
// branches missing from the sequence, impose no order.
func unmergedEarlierBranch(hop discover.Hop, siblings []discover.Hop) string {
	position := slices.Index(hop.Edge.Sequence, hop.Branch)
	if position < 0 {
		return ""
	}
	for _, earlier := range hop.Edge.Sequence[:position] {
		for _, sibling := range siblings {
			if sibling.Repo == hop.Repo && sibling.Branch == earlier && (sibling.PR == nil || !sibling.PR.Merged) {
				return earlier
			}
		}
	}
	return ""
}
