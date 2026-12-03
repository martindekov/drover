package validate

import (
	"github.com/bmatcuk/doublestar/v4"

	"github.com/martindekov/drover/internal/contract"
)

// AlwaysProtected holds the paths no Drover PR may touch, whatever the runbook
// says (DESIGN.md Section 10): workflows and secret manifests.
var AlwaysProtected = []string{contract.WorkflowsPath, "**/*secret*.yaml", "**/*secret*.yml"}

// CheckProtectedPaths returns the changed paths that match a protected
// pattern, from the runbook's list plus AlwaysProtected. An empty result
// means the diff is allowed. Patterns were validated when the runbook was
// parsed; one that still fails to match is ignored.
func CheckProtectedPaths(changedPaths, patterns []string) []string {
	var violations []string
	for _, path := range changedPaths {
		for _, pattern := range append(append([]string(nil), patterns...), AlwaysProtected...) {
			if matched, _ := doublestar.Match(pattern, path); matched {
				violations = append(violations, path)
				break
			}
		}
	}
	return violations
}
