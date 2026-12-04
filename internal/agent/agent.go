// Package agent defines what Drover asks of a coding agent (DESIGN.md
// Section 7). A Runner only edits files in a work directory, or for triage
// returns a verdict. It never pushes, opens PRs or decides whether a gate
// passed, and it gets no GitHub token.
package agent

import "context"

// TaskKind is what the runner is asked to do.
type TaskKind string

const (
	// Adopt applies the upstream change to the target following the runbook.
	Adopt TaskKind = "adopt"
	// Heal repairs a hop that conflicts or failed a gate or check.
	Heal TaskKind = "heal"
)

// Task is one request to a runner.
type Task struct {
	Kind TaskKind
	// WorkDir is the checked-out target repository, on the Drover branch.
	WorkDir string
	// UpstreamPath is the source repository checked out at the origin sha.
	UpstreamPath string
	// Component and TargetBranch are the DROVER_COMPONENT and
	// DROVER_TARGET_BRANCH values, for runners that need them directly.
	Component, TargetBranch string
	// UpstreamDiff is what changed in the source between the previous release
	// and this one (git diff base..sha), empty when there is no base. It says
	// what changed; the checkout at UpstreamPath is the ground truth.
	UpstreamDiff string
	// Instructions is the runbook body, the source release.md body and the
	// upstream notes.
	Instructions string
	// Feedback is the validation output of the previous attempt, if any.
	Feedback string
}

// Result is what a runner reports.
type Result struct {
	// Summary goes into the PR body.
	Summary string
}

// Runner performs a Task.
type Runner interface {
	Run(ctx context.Context, task Task) (Result, error)
}
