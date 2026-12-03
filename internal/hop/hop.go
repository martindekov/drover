// Package hop executes the actions reconcile decided (DESIGN.md Section 6):
// it clones the target, runs the preconditions, lets the runner edit, runs the
// gates, checks protected paths, then commits, pushes and opens or updates the
// PR. Everything that touches GitHub or runs a command is here, so reconcile
// itself stays pure.
//
//	hop.go     Executor, Outcome and the dispatch on action kind
//	adopt.go   the procedure for StartHop and RegenerateHop
//	git.go     git over the command line, with credentials kept out of args
//	pr.go      PR title, body and marker
package hop

import (
	"context"
	"fmt"

	"github.com/martindekov/drover/internal/agent"
	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/reconcile"
)

// Status is how executing one action ended.
type Status string

const (
	Opened    Status = "opened"    // a new PR was opened
	Updated   Status = "updated"   // an existing PR was regenerated
	Blocked   Status = "blocked"   // a precondition failed: not ready, no attempt used
	Unchanged Status = "unchanged" // the procedure produced no diff, nothing to propose
	Rejected  Status = "rejected"  // the diff touched a protected path
	Failed    Status = "failed"    // the gates still failed at the attempt cap
	Escalated Status = "escalated" // the PR was labelled needs-human
	DryRun    Status = "dry-run"   // everything ran except the push
	Skipped   Status = "skipped"   // nothing to execute for this action
)

// Outcome is the result of executing one action.
type Outcome struct {
	Status Status
	// Reason explains the status, for the plan output.
	Reason string
	// PRURL is the PR that was opened or updated.
	PRURL string
	// Diff is the proposed change, set for DryRun.
	Diff string
}

// Executor carries out reconcile actions.
type Executor struct {
	Client gh.Client
	Runner agent.Runner
	// Remote returns the clone URL of "org/repo". Default is GitHub over HTTPS;
	// tests point it at local bare repositories.
	Remote func(repo string) string
	// Token authenticates git over HTTPS. Only Drover's own git commands get
	// it; the runner and the sandboxed commands never do. Empty means none.
	Token string
	// Identity is the commit author and committer, "Name <email>". Commits are
	// signed off with it, as a bot's commits are.
	Identity string
	// DryRun stops before the push and returns the diff.
	DryRun bool
}

// Execute carries out one action. Actions with nothing to execute (noop,
// blocked by the queue rule, ambiguity) are Skipped.
func (executor *Executor) Execute(ctx context.Context, action reconcile.Action) (Outcome, error) {
	switch action.Kind {
	case reconcile.StartHop, reconcile.RegenerateHop:
		return executor.adopt(ctx, action)
	case reconcile.Escalate:
		return executor.escalate(ctx, action)
	}
	return Outcome{Status: Skipped, Reason: action.Reason}, nil
}

func (executor *Executor) escalate(ctx context.Context, action reconcile.Action) (Outcome, error) {
	if executor.DryRun {
		return Outcome{Status: DryRun, Reason: "would label " + reconcile.NeedsHumanLabel}, nil
	}
	err := executor.Client.AddLabels(ctx, action.Repo, action.PR, []string{reconcile.NeedsHumanLabel})
	if err != nil {
		return Outcome{}, fmt.Errorf("escalate %s#%d: %w", action.Repo, action.PR, err)
	}
	return Outcome{Status: Escalated, Reason: action.Reason}, nil
}
