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
		{"reconcile stub", []string{"reconcile"}, 2, "", "not implemented"},
		{"status stub", []string{"--dry-run", "status"}, 2, "", "not implemented"},
		{"unknown command", []string{"bogus"}, 2, "", "unknown command"},
		{"flag after command", []string{"reconcile", "--dry-run"}, 2, "", "not implemented"},
		{"config flag", []string{"--config", "x.yaml", "status"}, 2, "", "not implemented"},
		{"bad flag", []string{"--nope"}, 2, "", "unknown flag"},
		{"stub rejects args", []string{"status", "extra"}, 2, "", "Usage:"},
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
