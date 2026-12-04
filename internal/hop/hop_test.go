package hop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martindekov/drover/internal/agent"
	"github.com/martindekov/drover/internal/discover"
	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/gh/fake"
	"github.com/martindekov/drover/internal/marker"
	"github.com/martindekov/drover/internal/reconcile"
)

// The fixtures follow DESIGN.md Section 16: repo-a has a chart, repo-b
// aggregates it on master (placeholder version) and release (prerelease
// counter). The "remotes" are local bare repositories built here, so no
// network and no committed .git directories are involved.

const releaseA = `---
drover: v1
components:
  - name: component-a
    paths: [charts/component-a/**]
    trigger: merge
    branches: [master]
    targets:
      - repo: org/repo-b
        branches: [master, release]
---
# Release plan: repo-a
`

func runbookB(gates, preconditions string) string {
	return "---\ndrover: v1\npreconditions:\n" + preconditions + "\ngates:\n" + gates + "\nmax-attempts: 2\n---\n# Runbook: repo-b\nCopy the chart.\n"
}

const (
	defaultGates         = "  - test -f charts/component-a/Chart.yaml"
	publishedPrecondtion = `  - test -f "$DROVER_UPSTREAM_PATH/PUBLISHED"`
)

type fixture struct {
	root     string
	client   *fake.Client
	executor *Executor
	sha      string // origin sha in repo-a
}

func gitIn(t *testing.T, dir string, arguments ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "init.defaultBranch=master"}, arguments...)...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", arguments, dir, err, output)
	}
	return strings.TrimSpace(string(output))
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// makeRemote builds a bare repository at root/<name>.git. master gets files;
// branches maps an extra branch to the files it changes on top of master.
func makeRemote(t *testing.T, root, name string, files map[string]string, branches map[string]map[string]string) {
	t.Helper()
	work := t.TempDir()
	gitIn(t, work, "init", "--quiet")
	writeFiles(t, work, files)
	gitIn(t, work, "add", "--all")
	gitIn(t, work, "commit", "--quiet", "-m", "initial")
	for branch, changes := range branches {
		gitIn(t, work, "checkout", "--quiet", "-b", branch, "master")
		writeFiles(t, work, changes)
		gitIn(t, work, "add", "--all")
		gitIn(t, work, "commit", "--quiet", "-m", "branch "+branch)
	}
	gitIn(t, work, "checkout", "--quiet", "master")
	bare := filepath.Join(root, name+".git")
	if err := os.MkdirAll(filepath.Dir(bare), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "clone", "--quiet", "--bare", ".", bare)
}

func newFixture(t *testing.T, runbook string, runner agent.Runner) *fixture {
	t.Helper()
	root := t.TempDir()
	makeRemote(t, root, "org/repo-a", map[string]string{
		".github/drover/release.md":      releaseA,
		"charts/component-a/Chart.yaml":  "apiVersion: v2\nname: component-a\nversion: 1.10.0\n",
		"charts/component-a/values.yaml": "replicas: 2\n",
		"PUBLISHED":                      "yes\n",
	}, nil)
	makeRemote(t, root, "org/repo-b", map[string]string{
		".github/drover/runbook.md":      runbook,
		"charts/component-a/Chart.yaml":  "apiVersion: v2\nname: component-a\nversion: 0.0.0-dev\n",
		"charts/component-a/values.yaml": "replicas: 1\n",
	}, map[string]map[string]string{
		"release": {"charts/component-a/Chart.yaml": "apiVersion: v2\nname: component-a\nversion: 1.10.0-dev.0\n"},
	})
	client := fake.NewClient()
	if runner == nil {
		runner = agent.ScriptedRunner{}
	}
	return &fixture{
		root: root, client: client,
		sha: gitIn(t, filepath.Join(root, "org/repo-a.git"), "rev-parse", "master"),
		executor: &Executor{
			Client: client, Runner: runner,
			Remote: func(repo string) string { return filepath.Join(root, repo+".git") },
		},
	}
}

// startHop is the action reconcile produces for a new event in repo-a.
func (fixture *fixture) startHop(branch string) reconcile.Action {
	return reconcile.Action{
		Kind: reconcile.StartHop, Repo: "org/repo-b", Branch: branch, Attempt: 1,
		Chain: marker.ChainID("org/repo-a", "component-a", fixture.sha),
		Event: &discover.Event{Repo: "org/repo-a", Component: "component-a", Branch: "master", SHA: fixture.sha, PR: 12},
	}
}

func (fixture *fixture) fileOnBranch(t *testing.T, repo, branch, path string) string {
	t.Helper()
	return gitIn(t, filepath.Join(fixture.root, repo+".git"), "show", branch+":"+path)
}

func (fixture *fixture) branchExists(t *testing.T, repo, branch string) bool {
	t.Helper()
	command := exec.Command("git", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	command.Dir = filepath.Join(fixture.root, repo+".git")
	return command.Run() == nil
}

func mustExecute(t *testing.T, fixture *fixture, action reconcile.Action) Outcome {
	t.Helper()
	outcome, err := fixture.executor.Execute(context.Background(), action)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return outcome
}

func TestStartHopYieldsCorrectPRsOnBothBranches(t *testing.T) {
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion), nil)

	for _, branch := range []string{"master", "release"} {
		wantVersion := map[string]string{"master": "0.0.0-dev", "release": "1.10.0-dev.1"}[branch]
		action := fixture.startHop(branch)
		outcome := mustExecute(t, fixture, action)
		if outcome.Status != Opened || outcome.PRURL == "" {
			t.Fatalf("%s: got %+v", branch, outcome)
		}

		pushed := marker.BranchName(action.Chain, branch)
		chart := fixture.fileOnBranch(t, "org/repo-b", pushed, "charts/component-a/Chart.yaml")
		if !strings.HasSuffix(chart, "version: "+wantVersion) {
			t.Errorf("%s: chart version, want %s in:\n%s", branch, wantVersion, chart)
		}
		if values := fixture.fileOnBranch(t, "org/repo-b", pushed, "charts/component-a/values.yaml"); values != "replicas: 2" {
			t.Errorf("%s: values.yaml was not copied from upstream: %q", branch, values)
		}
		if message := gitIn(t, filepath.Join(fixture.root, "org/repo-b.git"), "log", "-1", "--format=%an <%ae>%n%B", pushed); !strings.Contains(message, "Drover <drover@drover.invalid>") ||
			!strings.Contains(message, "Signed-off-by: Drover <drover@drover.invalid>") {
			t.Errorf("%s: commit is not authored and signed off by Drover:\n%s", branch, message)
		}
	}

	if len(fixture.client.Created) != 2 {
		t.Fatalf("want 2 PRs, got %+v", fixture.client.Created)
	}
	created := fixture.client.Created[0]
	if created.Base != "release" {
		created = fixture.client.Created[1]
	}
	decoded, err := marker.Decode(created.Body)
	if err != nil {
		t.Fatalf("PR body has no valid marker: %v\n%s", err, created.Body)
	}
	if decoded.Hop != "org/repo-b@release" || decoded.Origin != "org/repo-a@"+fixture.sha || decoded.Attempt != 1 ||
		decoded.Component != "component-a" || decoded.Ref != "#12" {
		t.Errorf("unexpected marker %+v", decoded)
	}
	if created.Base != "release" || created.Head != marker.BranchName(decoded.Chain, "release") ||
		len(created.Labels) != 1 || created.Labels[0] != DroverLabel {
		t.Errorf("unexpected PR request %+v", created)
	}
}

func TestMissingPublishFileBlocksWithoutCommit(t *testing.T) {
	fixture := newFixture(t, runbookB(defaultGates, `  - test -f "$DROVER_UPSTREAM_PATH/NOT-PUBLISHED"`), nil)
	action := fixture.startHop("master")

	outcome := mustExecute(t, fixture, action)

	if outcome.Status != Blocked || !strings.Contains(outcome.Reason, "NOT-PUBLISHED") {
		t.Fatalf("got %+v", outcome)
	}
	if fixture.branchExists(t, "org/repo-b", marker.BranchName(action.Chain, "master")) || len(fixture.client.Created) != 0 {
		t.Error("a blocked hop must push nothing and open no PR")
	}
}

// runnerFunc adapts a function to agent.Runner.
type runnerFunc func(task agent.Task) (agent.Result, error)

func (function runnerFunc) Run(_ context.Context, task agent.Task) (agent.Result, error) {
	return function(task)
}

func TestProtectedPathIsRejected(t *testing.T) {
	runner := runnerFunc(func(task agent.Task) (agent.Result, error) {
		writeFiles(t, task.WorkDir, map[string]string{".github/workflows/ci.yml": "name: sneaky\n"})
		return agent.Result{}, nil
	})
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion), runner)
	action := fixture.startHop("master")

	outcome := mustExecute(t, fixture, action)

	if outcome.Status != Rejected || !strings.Contains(outcome.Reason, ".github/workflows/ci.yml") {
		t.Fatalf("got %+v", outcome)
	}
	if fixture.branchExists(t, "org/repo-b", marker.BranchName(action.Chain, "master")) || len(fixture.client.Created) != 0 {
		t.Error("a rejected diff must not be pushed")
	}
}

func TestDryRunPushesNothingAndReturnsTheDiff(t *testing.T) {
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion), nil)
	fixture.executor.DryRun = true
	action := fixture.startHop("release")

	outcome := mustExecute(t, fixture, action)

	if outcome.Status != DryRun || !strings.Contains(outcome.Diff, "+version: 1.10.0-dev.1") {
		t.Fatalf("got %+v", outcome)
	}
	if fixture.branchExists(t, "org/repo-b", marker.BranchName(action.Chain, "release")) || len(fixture.client.Created) != 0 {
		t.Error("a dry run must push nothing and open no PR")
	}
}

func TestGateFailureFeedsBackAndRunnerRepairs(t *testing.T) {
	var feedbacks []string
	scripted := agent.ScriptedRunner{}
	runner := runnerFunc(func(task agent.Task) (agent.Result, error) {
		feedbacks = append(feedbacks, task.Feedback)
		result, err := scripted.Run(context.Background(), task)
		if len(feedbacks) == 2 { // the second attempt fixes what the gate wants
			writeFiles(t, task.WorkDir, map[string]string{"fixed.txt": "yes\n"})
		}
		return result, err
	})
	fixture := newFixture(t, runbookB("  - test -f fixed.txt", publishedPrecondtion), runner)

	outcome := mustExecute(t, fixture, fixture.startHop("master"))

	if outcome.Status != Opened {
		t.Fatalf("got %+v", outcome)
	}
	if len(feedbacks) != 2 || feedbacks[0] != "" || !strings.Contains(feedbacks[1], "test -f fixed.txt") {
		t.Errorf("feedback was not passed to the second attempt: %q", feedbacks)
	}
}

func TestGatesStillFailingAtTheCapFail(t *testing.T) {
	fixture := newFixture(t, runbookB("  - test -f never.txt", publishedPrecondtion), nil)
	action := fixture.startHop("master")

	outcome := mustExecute(t, fixture, action)

	if outcome.Status != Failed || !strings.Contains(outcome.Reason, "never.txt") {
		t.Fatalf("got %+v", outcome)
	}
	if fixture.branchExists(t, "org/repo-b", marker.BranchName(action.Chain, "master")) || len(fixture.client.Created) != 0 {
		t.Error("a hop whose gates fail must not be pushed")
	}
}

func TestRunnerErrorIsAnErrorNotAFailure(t *testing.T) {
	boom := errors.New("model API is down")
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion),
		runnerFunc(func(agent.Task) (agent.Result, error) { return agent.Result{}, boom }))

	_, err := fixture.executor.Execute(context.Background(), fixture.startHop("master"))

	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestNoChangeIsUnchanged(t *testing.T) {
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion),
		runnerFunc(func(agent.Task) (agent.Result, error) { return agent.Result{}, nil }))

	if outcome := mustExecute(t, fixture, fixture.startHop("master")); outcome.Status != Unchanged {
		t.Fatalf("got %+v", outcome)
	}
}

func TestStartHopSkipsWhenThePRAlreadyExists(t *testing.T) {
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion), nil)
	action := fixture.startHop("master")
	fixture.client.PRs = append(fixture.client.PRs, gh.PR{
		Repo: "org/repo-b", Number: 3, State: "open", Head: marker.BranchName(action.Chain, "master"),
	})

	outcome := mustExecute(t, fixture, action)

	if outcome.Status != Skipped || len(fixture.client.Created) != 0 {
		t.Fatalf("got %+v, created %+v", outcome, fixture.client.Created)
	}
}

func TestRegenerateUpdatesTheExistingPR(t *testing.T) {
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion), nil)
	start := fixture.startHop("master")
	mustExecute(t, fixture, start)
	opened := fixture.client.PRs[0]

	regenerate := start
	regenerate.Kind, regenerate.PR = reconcile.RegenerateHop, opened.Number
	outcome := mustExecute(t, fixture, regenerate)

	if outcome.Status != Updated || len(fixture.client.Created) != 1 || len(fixture.client.Updated) != 1 {
		t.Fatalf("got %+v, created %d, updated %v", outcome, len(fixture.client.Created), fixture.client.Updated)
	}
}

func TestGatesFailingOnAnExistingPREscalates(t *testing.T) {
	fixture := newFixture(t, runbookB("  - test -f never.txt", publishedPrecondtion), nil)
	start := fixture.startHop("master")
	fixture.client.PRs = append(fixture.client.PRs, gh.PR{
		Repo: "org/repo-b", Number: 5, State: "open", Head: marker.BranchName(start.Chain, "master"),
	})
	regenerate := start
	regenerate.Kind, regenerate.PR = reconcile.RegenerateHop, 5

	outcome := mustExecute(t, fixture, regenerate)

	if outcome.Status != Failed || len(fixture.client.PRs[0].Labels) != 1 || fixture.client.PRs[0].Labels[0] != reconcile.NeedsHumanLabel {
		t.Fatalf("got %+v, labels %v", outcome, fixture.client.PRs[0].Labels)
	}
}

func TestEscalateLabelsThePR(t *testing.T) {
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion), nil)
	fixture.client.PRs = append(fixture.client.PRs, gh.PR{Repo: "org/repo-b", Number: 8, State: "open"})

	outcome := mustExecute(t, fixture, reconcile.Action{Kind: reconcile.Escalate, Repo: "org/repo-b", PR: 8, Reason: "conflicts"})

	if outcome.Status != Escalated || fixture.client.PRs[0].Labels[0] != reconcile.NeedsHumanLabel {
		t.Fatalf("got %+v, %v", outcome, fixture.client.PRs[0].Labels)
	}
}

func TestActionsWithNothingToExecuteAreSkipped(t *testing.T) {
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion), nil)
	for _, kind := range []reconcile.Kind{reconcile.Noop, reconcile.MarkBlocked, reconcile.FlagAmbiguity} {
		if outcome := mustExecute(t, fixture, reconcile.Action{Kind: kind, Reason: "x"}); outcome.Status != Skipped {
			t.Errorf("%s: got %+v", kind, outcome)
		}
	}
}

func TestParseIdentity(t *testing.T) {
	if _, err := parseIdentity("Drover <drover@example.org>"); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"", "Drover", "Drover drover@example.org", "<a@b>", "Drover <>"} {
		if _, err := parseIdentity(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestDispatchedReleaseGivesTheRunnerTheRangeDiff(t *testing.T) {
	var diff string
	runner := runnerFunc(func(task agent.Task) (agent.Result, error) {
		diff = task.UpstreamDiff
		return agent.ScriptedRunner{}.Run(context.Background(), task)
	})
	fixture := newFixture(t, runbookB(defaultGates, publishedPrecondtion), runner)
	// A second commit in repo-a is the release; the first is the previous one.
	workDir := filepath.Join(fixture.root, "work")
	gitIn(t, fixture.root, "clone", "--quiet", filepath.Join(fixture.root, "org/repo-a.git"), workDir)
	writeFiles(t, workDir, map[string]string{"charts/component-a/values.yaml": "replicas: 5\n"})
	gitIn(t, workDir, "commit", "--quiet", "-am", "Scale up")
	gitIn(t, workDir, "push", "--quiet", "origin", "HEAD:master")
	release := gitIn(t, workDir, "rev-parse", "HEAD")

	action := fixture.startHop("master")
	action.Event = &discover.Event{Repo: "org/repo-a", Component: "component-a", Branch: "master", SHA: release, Base: fixture.sha}

	outcome := mustExecute(t, fixture, action)

	if outcome.Status != Opened {
		t.Fatalf("got %+v", outcome)
	}
	if !strings.Contains(diff, "-replicas: 2") || !strings.Contains(diff, "+replicas: 5") {
		t.Errorf("runner did not get the range diff:\n%s", diff)
	}
	if body := fixture.client.Created[0].Body; !strings.Contains(body, "Changes since") || strings.Contains(body, "#0") {
		t.Errorf("PR body = %s", body)
	}
}
