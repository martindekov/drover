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
		{"not implemented", []string{"reconcile"}, 2},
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
