// Package gh is Drover's only door to GitHub. Everything the reconciler needs
// from GitHub goes through the Client interface, so reconcile logic is tested
// against fake.Client with no network, and the credential is handled in one place
// (token.go). The agent never sees any of it (DESIGN.md Section 10).
package gh

import (
	"context"
	"time"
)

// Repo is a repository as Drover sees it.
type Repo struct {
	Name          string // "org/repo"
	DefaultBranch string
}

// MergedPR is a pull request merged into Branch. Files lists the paths it
// touched, which is what path-based event matching needs.
type MergedPR struct {
	Number   int
	Title    string
	Branch   string // the base branch it merged into
	MergeSHA string // the merge commit: the origin sha for a merge trigger
	MergedAt time.Time
	Files    []string
}

// PR is a pull request found by label, usually a Drover PR. State is "open"
// or "closed"; a closed PR with Merged set was merged.
type PR struct {
	Repo   string // "org/repo" the PR lives in
	Number int
	URL    string
	State  string
	Merged bool
	Head   string // head branch name
	Base   string // base branch name
	Body   string // carries the Drover marker
	Labels []string
	// Behind is set when the base branch has moved on but the PR still merges
	// cleanly. Updating it is mechanical and uses no heal attempt.
	Behind bool
	// Conflicted is set when an open PR no longer merges cleanly into its
	// base. Fixing conflicts is repair work and uses a heal attempt.
	Conflicted bool
	// HumanEdited is set when someone other than the PR author pushed a
	// commit to the head branch. Drover then leaves the PR alone.
	HumanEdited bool
}

// Client is the minimal GitHub surface Drover needs. Add methods only when a
// caller needs them; write operations (open PR, label, tracking issue) arrive
// with the hop and tracking milestones.
type Client interface {
	// ListRepos returns the repositories carrying the given topic that this
	// credential can see.
	ListRepos(ctx context.Context, topic string) ([]Repo, error)
	// GetFile returns the file content at a ref. A missing file is an error
	// matching fs.ErrNotExist (test with errors.Is).
	GetFile(ctx context.Context, repo, ref, path string) ([]byte, error)
	// ListMergedPRs returns recently merged PRs into branch, newest first,
	// at most limit of them.
	ListMergedPRs(ctx context.Context, repo, branch string, limit int) ([]MergedPR, error)
	// SearchPRs returns PRs (open, closed or merged) carrying the label, across
	// every repository this credential can see.
	SearchPRs(ctx context.Context, label string) ([]PR, error)
}
