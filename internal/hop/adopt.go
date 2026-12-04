package hop

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/martindekov/drover/internal/agent"
	"github.com/martindekov/drover/internal/contract"
	"github.com/martindekov/drover/internal/discover"
	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/marker"
	"github.com/martindekov/drover/internal/reconcile"
	"github.com/martindekov/drover/internal/validate"
)

// RunbookPath is where a repository keeps its runbook.
const RunbookPath = ".github/drover/runbook.md"

// DefaultIdentity signs the commits Drover makes. The .invalid domain is on
// purpose: an address like drover@users.noreply.github.com would make GitHub
// attribute the commits to whoever owns the GitHub account "drover".
const DefaultIdentity = "Drover <drover@drover.invalid>"

// adoption is one StartHop or RegenerateHop being executed.
type adoption struct {
	executor *Executor
	action   reconcile.Action
	git      git
	runbook  *contract.Runbook
	// existing is the PR already serving the hop, nil when there is none.
	existing *gh.PR
	branch   string // the Drover branch, drover/<chain>/<target-branch>
	// targetDir is the clone of the target on the Drover branch, upstreamDir
	// the source at the origin sha, baseSHA the target tip the branch started
	// from.
	targetDir, upstreamDir, baseSHA string
	instructions                    string
	upstreamDiff                    string   // source change since the previous release, may be empty
	environment                     []string // the DROVER_* context
}

// adopt follows DESIGN.md Section 6: clone, branch, preconditions, edit, gates,
// protected paths, commit, push, open or update the PR.
func (executor *Executor) adopt(ctx context.Context, action reconcile.Action) (Outcome, error) {
	author, err := parseIdentity(cmp.Or(executor.Identity, DefaultIdentity))
	if err != nil {
		return Outcome{}, err
	}
	run := &adoption{
		executor: executor, action: action, branch: marker.BranchName(action.Chain, action.Branch),
		git: git{token: executor.Token, identity: author},
	}
	// Search lags behind a new PR, so the PR list is asked directly before
	// anything is built.
	if run.existing, err = executor.Client.FindPR(ctx, action.Repo, run.branch); err != nil {
		return Outcome{}, err
	}
	if run.existing != nil && action.Kind == reconcile.StartHop {
		return Outcome{Status: Skipped, PRURL: run.existing.URL,
			Reason: fmt.Sprintf("PR #%d already exists for this hop", run.existing.Number)}, nil
	}

	workspace, err := os.MkdirTemp("", "drover-hop-")
	if err != nil {
		return Outcome{}, err
	}
	defer os.RemoveAll(workspace)

	if err := run.prepare(ctx, workspace); err != nil {
		return Outcome{}, err
	}
	if blocked, err := run.failedPrecondition(ctx); err != nil || blocked != "" {
		return Outcome{Status: Blocked, Reason: blocked}, err
	}
	summary, failure, err := run.editUntilGatesPass(ctx)
	if err != nil {
		return Outcome{}, err
	}
	if failure != "" {
		return run.failed(ctx, failure)
	}
	return run.publish(ctx, summary)
}

// prepare clones the target on its branch and the source at the origin sha,
// creates the Drover branch and reads the contracts the agent needs.
func (run *adoption) prepare(ctx context.Context, workspace string) error {
	event := run.action.Event
	run.targetDir, run.upstreamDir = filepath.Join(workspace, "target"), filepath.Join(workspace, "upstream")

	if _, err := run.git.run(ctx, workspace, "clone", "--quiet", "--branch", run.action.Branch, "--single-branch",
		run.executor.remote(run.action.Repo), run.targetDir); err != nil {
		return err
	}
	if _, err := run.git.run(ctx, workspace, "clone", "--quiet", "--no-checkout", run.executor.remote(event.Repo), run.upstreamDir); err != nil {
		return err
	}
	if _, err := run.git.run(ctx, run.upstreamDir, "checkout", "--quiet", "--detach", event.SHA); err != nil {
		return err
	}
	var err error
	if event.Base != "" {
		if run.upstreamDiff, err = run.git.run(ctx, run.upstreamDir, "diff", "--no-color", event.Base, event.SHA); err != nil {
			return fmt.Errorf("diff %s..%s of %s: %w", event.Base, event.SHA, event.Repo, err)
		}
		run.upstreamDiff = capDiff(run.upstreamDiff)
	}
	if run.baseSHA, err = run.git.run(ctx, run.targetDir, "rev-parse", "HEAD"); err != nil {
		return err
	}
	if _, err := run.git.run(ctx, run.targetDir, "checkout", "--quiet", "-b", run.branch); err != nil {
		return err
	}

	// The runbook is read from the checkout, at the base tip being changed.
	runbookContent, err := os.ReadFile(filepath.Join(run.targetDir, RunbookPath))
	if err != nil {
		return fmt.Errorf("%s@%s has no usable runbook: %w", run.action.Repo, run.action.Branch, err)
	}
	if run.runbook, err = contract.ParseRunbook(bytes.NewReader(runbookContent)); err != nil {
		return fmt.Errorf("%s@%s runbook: %w", run.action.Repo, run.action.Branch, err)
	}
	sourceRelease, err := os.ReadFile(filepath.Join(run.upstreamDir, discover.ReleasePath))
	if err != nil {
		return fmt.Errorf("%s@%s has no release.md: %w", event.Repo, event.SHA, err)
	}
	release, err := contract.ParseRelease(bytes.NewReader(sourceRelease))
	if err != nil {
		return fmt.Errorf("%s@%s release.md: %w", event.Repo, event.SHA, err)
	}
	run.instructions = run.runbook.Body + "\n\n" + release.Body
	run.environment = []string{
		"DROVER_COMPONENT=" + event.Component, "DROVER_UPSTREAM_REPO=" + event.Repo,
		"DROVER_UPSTREAM_SHA=" + event.SHA, "DROVER_UPSTREAM_PATH=" + run.upstreamDir,
		"DROVER_TARGET_BRANCH=" + run.action.Branch,
	}
	return nil
}

// failedPrecondition runs the preconditions in order and returns a message for
// the first one that fails. A failure means "not ready yet": no agent call and
// no attempt used.
func (run *adoption) failedPrecondition(ctx context.Context) (string, error) {
	for _, command := range run.runbook.Preconditions {
		result, err := validate.RunCommand(ctx, run.targetDir, command, validate.Options{Env: run.environment})
		switch {
		case err != nil:
			return "", err
		case !result.Passed():
			return fmt.Sprintf("precondition %q failed: %s", command, tail(result.Output)), nil
		}
	}
	return "", nil
}

// editUntilGatesPass is the self-heal loop, controlled by Go and not by the
// agent: run the runner, run the gates, and on failure feed the gate output
// back, up to the runbook's cap. It returns the runner's summary, or the last
// gate failure when the cap is reached.
func (run *adoption) editUntilGatesPass(ctx context.Context) (summary, failure string, err error) {
	for range run.runbook.MaxAttempts {
		result, err := run.executor.Runner.Run(ctx, run.task(failure))
		if err != nil {
			return "", "", fmt.Errorf("runner: %w", err)
		}
		if failure, err = run.failedGate(ctx); err != nil || failure == "" {
			return result.Summary, "", err
		}
	}
	return "", failure, nil
}

func (run *adoption) task(feedback string) agent.Task {
	kind := agent.Adopt
	if run.existing != nil && run.existing.Body != "" {
		// A higher attempt than the PR carries is repair work.
		if existing, err := marker.Decode(run.existing.Body); err == nil && existing.Attempt < run.action.Attempt {
			kind = agent.Heal
		}
	}
	return agent.Task{
		Kind: kind, WorkDir: run.targetDir, UpstreamPath: run.upstreamDir,
		Component: run.action.Event.Component, TargetBranch: run.action.Branch,
		Instructions: run.instructions, UpstreamDiff: run.upstreamDiff, Feedback: feedback,
	}
}

// failedGate runs the gates and returns the output of the first failing one.
// Drover runs them; the agent never decides whether a gate passed.
func (run *adoption) failedGate(ctx context.Context) (string, error) {
	for _, command := range run.runbook.Gates {
		result, err := validate.RunCommand(ctx, run.targetDir, command, validate.Options{Env: run.environment})
		switch {
		case err != nil:
			return "", err
		case !result.Passed():
			return fmt.Sprintf("gate %q failed (exit %d):\n%s", command, result.ExitCode, result.Output), nil
		}
	}
	return "", nil
}

// failed reports a hop whose gates still fail at the cap. A PR that already
// exists is handed to a human.
func (run *adoption) failed(ctx context.Context, failure string) (Outcome, error) {
	outcome := Outcome{Status: Failed, Reason: fmt.Sprintf("gates still failing after %d attempts: %s",
		run.runbook.MaxAttempts, tail(failure))}
	if run.existing != nil && !run.executor.DryRun {
		return outcome, run.executor.Client.AddLabels(ctx, run.action.Repo, run.existing.Number, []string{reconcile.NeedsHumanLabel})
	}
	return outcome, nil
}

// publish checks the diff, commits, and unless this is a dry run pushes the
// branch and opens or updates the PR.
func (run *adoption) publish(ctx context.Context, summary string) (Outcome, error) {
	changed, err := validate.ChangedFiles(ctx, run.targetDir, run.baseSHA)
	if err != nil {
		return Outcome{}, err
	}
	if len(changed) == 0 {
		return Outcome{Status: Unchanged, Reason: "the procedure produced no change"}, nil
	}
	if violations := validate.CheckProtectedPaths(changed, run.runbook.ProtectedPaths); len(violations) > 0 {
		return Outcome{Status: Rejected, Reason: "diff touches protected paths: " + strings.Join(violations, ", ")}, nil
	}

	message := commitTitle(run.action) + "\n\n* " + strings.ReplaceAll(summary, "\n", " ") +
		"\n* Chain " + run.action.Chain + ", origin " + run.action.Event.Repo + "@" + run.action.Event.SHA
	if _, err := run.git.run(ctx, run.targetDir, "commit", "--quiet", "--signoff", "-m", message); err != nil {
		return Outcome{}, err
	}
	if run.executor.DryRun {
		diff, err := run.git.run(ctx, run.targetDir, "diff", run.baseSHA, "HEAD")
		return Outcome{Status: DryRun, Diff: diff, Reason: "would push " + run.branch}, err
	}

	// The branch is Drover's own and reconcile has already ruled out a human
	// edit, so a regeneration may replace it.
	if _, err := run.git.run(ctx, run.targetDir, "push", "--quiet", "--force", "origin", run.branch); err != nil {
		return Outcome{}, err
	}
	body := prBody(run.action, summary)
	if run.existing != nil {
		err := run.executor.Client.UpdatePRBody(ctx, run.action.Repo, run.existing.Number, body)
		return Outcome{Status: Updated, PRURL: run.existing.URL, Reason: "regenerated from the new base tip"}, err
	}
	pr, err := run.executor.Client.CreatePR(ctx, gh.NewPR{
		Repo: run.action.Repo, Title: commitTitle(run.action), Body: body,
		Head: run.branch, Base: run.action.Branch, Labels: []string{DroverLabel},
	})
	return Outcome{Status: Opened, PRURL: pr.URL}, err
}

// remote returns the clone URL of a repository.
func (executor *Executor) remote(repo string) string {
	if executor.Remote != nil {
		return executor.Remote(repo)
	}
	return "https://github.com/" + repo + ".git"
}

// tail keeps the end of a command's output, where the error usually is.
func tail(output string) string {
	const limit = 800
	output = strings.TrimSpace(output)
	if len(output) > limit {
		return "..." + output[len(output)-limit:]
	}
	return output
}

// capDiff keeps a very large upstream diff from flooding the runner's prompt;
// the checkout at the origin sha stays the ground truth.
func capDiff(diff string) string {
	const limit = 60_000
	if len(diff) > limit {
		return diff[:limit] + "\n... (diff truncated; read the upstream checkout for the rest)"
	}
	return diff
}
