package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeContract(t *testing.T, repoDir, name, content string) {
	t.Helper()
	dir := filepath.Join(repoDir, ".github", "drover")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestContractCheck(t *testing.T) {
	validRelease := "---\ndrover: v1\ncomponents:\n  - name: c\n---\n"
	tests := []struct {
		name       string
		release    string
		runbook    string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"both valid", validRelease, "---\ndrover: v1\n---\n", 0, "result: OK", ""},
		{"release only", validRelease, "", 0, "runbook.md: not found", ""},
		{"runbook only", "", "---\ndrover: v1\n---\n", 0, "release.md: not found", ""},
		{"invalid release", "---\ndrover: v9\n---\n", "", 1, "release.md: INVALID", "unsupported drover version"},
		{"invalid runbook", validRelease, "---\ndrover: v1\nbogus: 1\n---\n", 1, "runbook.md: INVALID", "bogus"},
		{"neither", "", "", 1, "", "no release.md or runbook.md found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.release != "" {
				writeContract(t, dir, "release.md", tt.release)
			}
			if tt.runbook != "" {
				writeContract(t, dir, "runbook.md", tt.runbook)
			}
			var out, errb bytes.Buffer
			if got := run([]string{"contract", "check", dir}, &out, &errb); got != tt.wantCode {
				t.Errorf("exit = %d, want %d\nstdout: %s\nstderr: %s", got, tt.wantCode, out.String(), errb.String())
			}
			if !strings.Contains(out.String(), tt.wantStdout) {
				t.Errorf("stdout %q missing %q", out.String(), tt.wantStdout)
			}
			if !strings.Contains(errb.String(), tt.wantStderr) {
				t.Errorf("stderr %q missing %q", errb.String(), tt.wantStderr)
			}
		})
	}
}

func TestContractUsage(t *testing.T) {
	// Bare "contract" prints its help to stdout and exits 2.
	var out, errb bytes.Buffer
	if got := run([]string{"contract"}, &out, &errb); got != 2 || !strings.Contains(out.String(), "Available Commands:") && strings.Contains(out.String(), "check") {
		t.Errorf("bare contract = %d, stdout %q", got, out.String())
	}
	// Usage errors print the error and the command's usage to stderr.
	for _, args := range [][]string{
		{"contract", "check"},
		{"contract", "check", "a", "b"},
		{"contract", "lint", "x"},
	} {
		out.Reset()
		errb.Reset()
		if got := run(args, &out, &errb); got != 2 || !strings.Contains(errb.String(), "Usage:") {
			t.Errorf("run(%v) = %d, stderr %q", args, got, errb.String())
		}
	}
}

func TestContractCheckNonexistentDir(t *testing.T) {
	var out, errb bytes.Buffer
	if got := run([]string{"contract", "check", filepath.Join(t.TempDir(), "nope")}, &out, &errb); got != 1 {
		t.Errorf("exit = %d, want 1", got)
	}
}
