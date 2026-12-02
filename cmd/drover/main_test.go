package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"help flag", []string{"--help"}, 0, "reconcile", ""},
		{"help command", []string{"help"}, 0, "status", ""},
		{"no command", nil, 2, "Usage:", ""},
		{"global flag before command", []string{"--dry-run", "reconcile"}, 1, "", "--owner"},
		{"unknown command", []string{"bogus"}, 2, "", "unknown command"},
		{"flag after command", []string{"reconcile", "--dry-run"}, 1, "", "--owner"},
		{"config flag", []string{"--config", "x.yaml", "reconcile"}, 1, "", "--owner"},
		{"status without scope", []string{"status"}, 1, "", "--owner"},
		{"bad flag", []string{"--nope"}, 2, "", "unknown flag"},
		{"reconcile rejects args", []string{"reconcile", "extra"}, 2, "", "Usage:"},
		{"status rejects args", []string{"status", "extra"}, 2, "", "Usage:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			if got := run(tt.args, &out, &errb); got != tt.wantCode {
				t.Errorf("exit code = %d, want %d", got, tt.wantCode)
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
