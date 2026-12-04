// Package e2e holds black-box tests that build the real drover binary and run
// it against the mock repositories in this directory (DESIGN.md Section 16).
//
// Everything here is local: no network, no credentials. Tests that talk to
// GitHub will be added behind a build tag (see README.md).
package e2e

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martindekov/drover/internal/contract"
)

// binary is the path of the drover binary built once by TestMain.
var binary string

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "drover-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)

	binary = filepath.Join(dir, "drover")
	build := exec.Command("go", "build", "-o", binary, "./cmd/drover")
	build.Dir = ".." // the module root
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building drover: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// drover runs the binary and returns stdout, stderr and the exit code.
func drover(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		code = ee.ExitCode()
	default:
		t.Fatalf("running drover: %v", err)
	}
	return out.String(), errb.String(), code
}

// mockRepos lists the mock repository directories (those with a .github dir).
func mockRepos(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var repos []string
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(e.Name(), ".github")); err == nil && e.IsDir() {
			repos = append(repos, e.Name())
		}
	}
	if len(repos) == 0 {
		t.Fatal("no mock repositories found in e2e/")
	}
	return repos
}

// Every mock repository must stay valid, so fixtures cannot rot.
func TestMockReposAreValid(t *testing.T) {
	for _, repo := range mockRepos(t) {
		t.Run(repo, func(t *testing.T) {
			stdout, stderr, code := drover(t, "contract", "check", repo)
			if code != 0 || !strings.Contains(stdout, "result: OK") {
				t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
		})
	}
}

func TestCheckPrintsChainEdges(t *testing.T) {
	stdout, _, code := drover(t, "contract", "check", "repo-b")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"-> org/repo-c [master]",
		"<- org/repo-a (component-a)",
		"protected paths: [secrets/**, .github/workflows/**]",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}
}

// status runs against the mock repositories plus fixture.yaml: two chains
// (repo-a -> repo-b and, after repo-b releases, repo-b -> repo-c) and one
// labelled PR whose marker is missing.
func TestStatusShowsRecursiveChains(t *testing.T) {
	stdout, stderr, code := drover(t, "status", "--fixture", ".", "--show", "merged")
	if code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, stderr)
	}
	for _, want := range []string{
		"Repositories (3 enrolled)",
		"org/repo-a/component-a@a1a1a1a",
		"-> org/repo-b@master",
		"merged #8",
		"-> org/repo-c@master",
		"pending",
		"org/repo-c#3: no drover marker found",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}
	// The docs-only merge and the master merge of repo-b are not events.
	if strings.Contains(stdout, "a0a0a0a") || strings.Contains(stdout, "b0b0b0b") {
		t.Errorf("non-events listed:\n%s", stdout)
	}
}

// Each scenario file is a small story over the mock repositories; reconcile
// prints the plan and the test pins the interesting lines.
func TestReconcileScenarios(t *testing.T) {
	tests := []struct {
		scenario string
		want     []string
		notWant  []string
	}{
		{"fresh-release.yaml",
			[]string{"org/repo-b@master attempt=1", "org/repo-b@release attempt=1", "(2 actions"},
			[]string{"blocked"}}, // only the newest of three merges starts
		{"queue.yaml",
			[]string{"PR open and healthy", "blocked", "queued behind chain"},
			[]string{"start-hop"}},
		{"parallel.yaml",
			[]string{"PR open and healthy", "start-hop", "(4 actions"},
			[]string{"blocked"}},
		{"sequence.yaml",
			[]string{"start-hop", "org/repo-b@master attempt=1", "blocked", "waiting for org/repo-b@master to merge first"},
			[]string{"org/repo-b@release attempt=1"}},
		{"sequence-after-master-merged.yaml",
			[]string{"merged #7", "start-hop", "org/repo-b@release attempt=1"},
			[]string{"blocked"}},
		{"behind-base.yaml",
			[]string{"org/repo-b@master #7 attempt=1", "org/repo-b@release #8 attempt=3", "no attempt used"},
			[]string{"escalate"}},
		{"conflict-and-escalate.yaml",
			[]string{"org/repo-b@master #7 attempt=2", "escalate", "org/repo-b@release #8"},
			[]string{"start-hop"}},
		{"human-edit.yaml",
			[]string{"hands off", "start-hop", "org/repo-b@release attempt=1"},
			[]string{"regenerate-hop"}},
	}
	for _, test := range tests {
		t.Run(test.scenario, func(t *testing.T) {
			stdout, stderr, code := drover(t, "reconcile", "--fixture", ".",
				"--scenario", filepath.Join("scenarios", test.scenario))
			if code != 0 {
				t.Fatalf("exit %d\nstderr: %s", code, stderr)
			}
			for _, want := range test.want {
				if !strings.Contains(stdout, want) {
					t.Errorf("output missing %q:\n%s", want, stdout)
				}
			}
			for _, notWant := range test.notWant {
				if strings.Contains(stdout, notWant) {
					t.Errorf("output has unexpected %q:\n%s", notWant, stdout)
				}
			}
		})
	}
}

// fixture.yaml already carries a started chain for each repo, so a pass over it
// only looks at what those chains still need.
func TestReconcileDefaultFixtureOnlyContinuesTheChains(t *testing.T) {
	stdout, stderr, code := drover(t, "reconcile", "--fixture", ".")
	if code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, stderr)
	}
	// The repo-a chain is complete; the one new thing is repo-b's own release
	// starting the hop into repo-c.
	if strings.Count(stdout, "start-hop") != 1 || !strings.Contains(stdout, "org/repo-c@master") {
		t.Fatalf("expected exactly the repo-b -> repo-c hop to start:\n%s", stdout)
	}
}

func TestStatusNeedsAScope(t *testing.T) {
	if _, stderr, code := drover(t, "status"); code != 1 || !strings.Contains(stderr, "--owner") {
		t.Errorf("exit %d, stderr: %s", code, stderr)
	}
}

// Process exit codes (as opposed to run()'s return value) for a broken repo.
func TestExitCodes(t *testing.T) {
	bad := t.TempDir()
	dir := filepath.Join(bad, ".github", "drover")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "release.md"), []byte("---\ndrover: v9\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		args []string
		want int
	}{
		{"invalid contract", []string{"contract", "check", bad}, 1},
		{"missing argument", []string{"contract", "check"}, 2},
		{"unknown command", []string{"bogus"}, 2},
		{"reconcile needs a scope", []string{"reconcile"}, 1},
		{"help", []string{"--help"}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, stderr, code := drover(t, tt.args...); code != tt.want {
				t.Errorf("exit = %d, want %d (stderr: %s)", code, tt.want, stderr)
			}
		})
	}
}

// The synthetic chain repo-a -> repo-b -> repo-c has consent on both edges and
// none between repo-a and repo-c.
func TestChainConsent(t *testing.T) {
	load := func(repo string) *contract.Release {
		f, err := os.Open(filepath.Join(repo, ".github", "drover", "release.md"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		r, err := contract.ParseRelease(f)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b, c := load("repo-a"), load("repo-b"), load("repo-c")

	ab := contract.Consent("org/repo-a", a, "component-a", "org/repo-b", b)
	if !ab.Allowed || strings.Join(ab.Branches, ",") != "master,release" {
		t.Errorf("repo-a -> repo-b: %+v", ab)
	}
	bc := contract.Consent("org/repo-b", b, "component-a", "org/repo-c", c)
	if !bc.Allowed || strings.Join(bc.Branches, ",") != "master" {
		t.Errorf("repo-b -> repo-c: %+v", bc)
	}
	if ac := contract.Consent("org/repo-a", a, "component-a", "org/repo-c", c); ac.Allowed {
		t.Errorf("repo-a -> repo-c must not be allowed: %+v", ac)
	}
}
