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

// Commit is a commit as the release trigger needs it: the full sha a ref
// resolves to, and its subject line.
type Commit struct {
	SHA   string
	Title string
	Date  time.Time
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
	// HumanEdited is set when a commit on the head branch has a different
	// author than the PR's first commit (which is Drover's). Drover then leaves the PR alone.
	HumanEdited bool
}

// NewPR is a pull request to open. Labels are added right after creation.
type NewPR struct {
	Repo   string // "org/repo"
	Title  string
	Body   string // carries the Drover marker
	Head   string // head branch name, already pushed
	Base   string // base branch name
	Labels []string
}

// Check is one check run on a commit: a stage of the repository's own CI.
// Status is "queued", "in_progress" or "completed"; Conclusion is set once
// completed ("success", "failure", "cancelled", "timed_out", ...).
type Check struct {
	Name       string
	Status     string
	Conclusion string
}

// Client is the minimal GitHub surface Drover needs. Add methods only when a
// caller needs them; tracking issues arrive with the tracking milestone.
type Client interface {
	// ListRepos returns the repositories carrying the given topic that this
	// credential can see.
	ListRepos(ctx context.Context, topic string) ([]Repo, error)
	// GetFile returns the file content at a ref. A missing file is an error
	// matching fs.ErrNotExist (test with errors.Is).
	GetFile(ctx context.Context, repo, ref, path string) ([]byte, error)
	// GetCommit resolves a ref (a short or full sha, a branch or a tag) to the
	// commit it names. An unknown ref is an error matching fs.ErrNotExist.
	GetCommit(ctx context.Context, repo, ref string) (Commit, error)
	// ListMergedPRs returns recently merged PRs into branch, newest first,
	// at most limit of them.
	ListMergedPRs(ctx context.Context, repo, branch string, limit int) ([]MergedPR, error)
	// SearchPRs returns PRs (open, closed or merged) carrying the label, across
	// every repository this credential can see.
	SearchPRs(ctx context.Context, label string) ([]PR, error)

	// FindPR returns the PR (open, closed or merged) whose head is the branch,
	// or nil when there is none. Unlike SearchPRs it reads the pull request
	// list directly, so it does not lag behind a PR opened seconds ago; it is
	// the duplicate-PR guard before CreatePR.
	FindPR(ctx context.Context, repo, head string) (*PR, error)
	// CreatePR opens a PR from an already pushed branch and adds its labels.
	// Labels that do not exist yet are created by GitHub.
	CreatePR(ctx context.Context, request NewPR) (PR, error)
	// UpdatePRBody replaces the description of a PR, which holds the marker.
	UpdatePRBody(ctx context.Context, repo string, number int, body string) error
	// AddLabels adds labels to a PR.
	AddLabels(ctx context.Context, repo string, number int, labels []string) error
	// ClosePR comments on a PR and closes it without merging.
	ClosePR(ctx context.Context, repo string, number int, comment string) error
	// DeleteBranch deletes a branch. A branch that is already gone is not an
	// error, so a cancel can be repeated.
	DeleteBranch(ctx context.Context, repo, branch string) error
	// ListTags returns the names of the tags starting with prefix.
	ListTags(ctx context.Context, repo, prefix string) ([]string, error)
	// CreateTag creates a lightweight tag at a commit. An existing tag of that
	// name is not an error, so a cancel can be repeated.
	CreateTag(ctx context.Context, repo, name, sha string) error
	// ListChecks returns the check runs of a commit (a sha or branch), which
	// is how a failing check on a Drover PR is detected.
	ListChecks(ctx context.Context, repo, ref string) ([]Check, error)
}
