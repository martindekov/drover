package validate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRunCommandScrubsEnvironment(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "secret-token-value")
	t.Setenv("GH_TOKEN", "secret-gh-value")
	t.Setenv("LANG", "C")
	result, err := RunCommand(context.Background(), t.TempDir(), "env", Options{Env: []string{"DROVER_COMPONENT=component-a"}})
	if err != nil || !result.Passed() {
		t.Fatalf("err=%v result=%+v", err, result)
	}
	for _, forbidden := range []string{"secret-token-value", "secret-gh-value", "GITHUB_TOKEN", "GH_TOKEN"} {
		if strings.Contains(result.Output, forbidden) {
			t.Errorf("environment leaked %q:\n%s", forbidden, result.Output)
		}
	}
	for _, wanted := range []string{"DROVER_COMPONENT=component-a", "PATH=", "LANG=C"} {
		if !strings.Contains(result.Output, wanted) {
			t.Errorf("environment is missing %q:\n%s", wanted, result.Output)
		}
	}
}

func TestRunCommandExitCode(t *testing.T) {
	result, err := RunCommand(context.Background(), t.TempDir(), "echo broken; exit 3", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Passed() || result.ExitCode != 3 || !strings.Contains(result.Output, "broken") {
		t.Errorf("unexpected result %+v", result)
	}
}

func TestRunCommandTimeoutKillsChildren(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "survived")
	started := time.Now()
	result, err := RunCommand(context.Background(), t.TempDir(), "(sleep 2; touch "+marker+") & wait", Options{Timeout: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if !result.TimedOut || result.Passed() || time.Since(started) > 1500*time.Millisecond {
		t.Errorf("expected a quick timeout, got %+v after %v", result, time.Since(started))
	}
	time.Sleep(2200 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Error("a child process outlived the timeout")
	}
}

func TestRunCommandOutputLimit(t *testing.T) {
	result, err := RunCommand(context.Background(), t.TempDir(), "head -c 100000 /dev/zero | tr \\0 x", Options{MaxOutput: 1000})
	if err != nil || !result.Passed() {
		t.Fatalf("err=%v result.ExitCode=%d", err, result.ExitCode)
	}
	if len(result.Output) != 1000 || !result.Truncated {
		t.Errorf("output length %d, truncated %v", len(result.Output), result.Truncated)
	}
}

func TestCheckProtectedPaths(t *testing.T) {
	tests := []struct {
		name    string
		changed []string
		want    []string
	}{
		{"workflow", []string{"charts/a/Chart.yaml", ".github/workflows/ci.yml"}, []string{".github/workflows/ci.yml"}},
		{"secret manifest", []string{"deploy/db-secret.yaml"}, []string{"deploy/db-secret.yaml"}},
		{"runbook pattern", []string{"charts/a/values.yaml", "docs/x.md"}, []string{"docs/x.md"}},
		{"allowed", []string{"charts/a/Chart.yaml", "charts/a/templates/svc.yaml"}, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := CheckProtectedPaths(test.changed, []string{"docs/**"})
			if !slices.Equal(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}

func gitRun(t *testing.T, dir string, arguments ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.org"}, arguments...)...)
	command.Dir = dir
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", arguments, err, output)
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChangedFilesSeesRenameDeleteAndNewFiles(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	write(t, dir, ".github/workflows/ci.yml", "name: ci\nsteps: one two three four five six\n")
	write(t, dir, "old/gone.txt", "to be deleted\n")
	write(t, dir, "keep.txt", "unchanged\n")
	gitRun(t, dir, "add", "--all")
	gitRun(t, dir, "commit", "-q", "-m", "base")

	if err := os.MkdirAll(filepath.Join(dir, "charts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, ".github/workflows/ci.yml"), filepath.Join(dir, "charts/ci.yml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "old/gone.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "charts/new.yaml", "fresh: true\n")

	got, err := ChangedFiles(context.Background(), dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".github/workflows/ci.yml", "charts/ci.yml", "charts/new.yaml", "old/gone.txt"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// Moving a workflow out of its directory must still be caught.
	if violations := CheckProtectedPaths(got, nil); !slices.Equal(violations, []string{".github/workflows/ci.yml"}) {
		t.Errorf("rename out of a protected path not caught: %v", violations)
	}
}

func TestChangedFilesNoChanges(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	write(t, dir, "a.txt", "a\n")
	gitRun(t, dir, "add", "--all")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	got, err := ChangedFiles(context.Background(), dir, "HEAD")
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, err %v", got, err)
	}
}
