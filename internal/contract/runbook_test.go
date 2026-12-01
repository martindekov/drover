package contract

import (
	"strings"
	"testing"
)

const runbookFull = `---
drover: v1
preconditions:
  - helm show chart component-a --repo https://charts.example.org
gates:
  - helm dependency update .
  - helm template . | kubeconform -strict
wait-for: [image-build, integration]
protected-paths:
  - secrets/**
max-attempts: 5
---
# Runbook: repo-b

Copy the chart.
`

func TestParseRunbook(t *testing.T) {
	rb, err := ParseRunbook(strings.NewReader(runbookFull))
	if err != nil {
		t.Fatal(err)
	}
	if rb.MaxAttempts != 5 || len(rb.Gates) != 2 || len(rb.Preconditions) != 1 || len(rb.WaitFor) != 2 {
		t.Errorf("unexpected runbook: %+v", rb)
	}
	if got := rb.ProtectedPaths; len(got) != 2 || got[0] != "secrets/**" || got[1] != WorkflowsPath {
		t.Errorf("protected paths = %v", got)
	}
	if !strings.Contains(rb.Body, "Copy the chart.") {
		t.Errorf("body = %q", rb.Body)
	}
}

func TestRunbookDefaults(t *testing.T) {
	rb, err := ParseRunbook(strings.NewReader("---\ndrover: v1\n---\nbody"))
	if err != nil {
		t.Fatal(err)
	}
	if rb.MaxAttempts != DefaultMaxAttempts {
		t.Errorf("max attempts = %d", rb.MaxAttempts)
	}
	if len(rb.ProtectedPaths) != 1 || rb.ProtectedPaths[0] != WorkflowsPath {
		t.Errorf("protected paths = %v", rb.ProtectedPaths)
	}
}

func TestParseRunbookErrors(t *testing.T) {
	tests := []struct{ name, in, wantErr string }{
		{"unknown version", "---\ndrover: v9\n---\n", "unsupported"},
		{"missing version", "---\ngates: [x]\n---\n", "missing"},
		{"unknown field", "---\ndrover: v1\nretries: 3\n---\n", "retries"},
		{"negative attempts", "---\ndrover: v1\nmax-attempts: -1\n---\n", "negative"},
		{"empty gate", "---\ndrover: v1\ngates: [\"\"]\n---\n", "empty entry"},
		{"no delimiter", "drover: v1\n", "missing frontmatter"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseRunbook(strings.NewReader(tt.in))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}
