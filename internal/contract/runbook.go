package contract

import (
	"fmt"
	"io"
)

// DefaultMaxAttempts applies when a runbook leaves max-attempts unset.
const DefaultMaxAttempts = 3

// WorkflowsPath is always protected, whatever the runbook says.
const WorkflowsPath = ".github/workflows/**"

// Runbook is the parsed .github/drover/runbook.md.
type Runbook struct {
	Drover         string   `yaml:"drover"`
	Preconditions  []string `yaml:"preconditions"`
	Gates          []string `yaml:"gates"`
	WaitFor        []string `yaml:"wait-for"`
	ProtectedPaths []string `yaml:"protected-paths"`
	MaxAttempts    int      `yaml:"max-attempts"`
	// AllowActions is the allowlist of typed actions the node may request
	// (DESIGN.md Section 7.1). Unused in the hack-week build.
	AllowActions []string `yaml:"allow-actions"`
	// Body is the prose procedure for the agent.
	Body string `yaml:"-"`
}

// ParseRunbook parses and validates a runbook.md, applying defaults.
func ParseRunbook(r io.Reader) (*Runbook, error) {
	front, body, err := Split(r)
	if err != nil {
		return nil, err
	}
	var rb Runbook
	if err := decodeStrict(front, &rb); err != nil {
		return nil, err
	}
	rb.Body = body
	if err := rb.Validate(); err != nil {
		return nil, err
	}
	return &rb, nil
}

// Validate checks a Runbook and applies defaults (max-attempts, protected
// workflows path).
func (b *Runbook) Validate() error {
	if err := checkVersion(b.Drover); err != nil {
		return err
	}
	if b.MaxAttempts < 0 {
		return fmt.Errorf("max-attempts must not be negative, got %d", b.MaxAttempts)
	}
	if b.MaxAttempts == 0 {
		b.MaxAttempts = DefaultMaxAttempts
	}
	for name, list := range map[string][]string{
		"preconditions": b.Preconditions, "gates": b.Gates, "wait-for": b.WaitFor,
		"protected-paths": b.ProtectedPaths, "allow-actions": b.AllowActions,
	} {
		if err := nonEmpty(name, list); err != nil {
			return err
		}
	}
	for _, p := range b.ProtectedPaths {
		if p == WorkflowsPath {
			return nil
		}
	}
	b.ProtectedPaths = append(b.ProtectedPaths, WorkflowsPath)
	return nil
}
