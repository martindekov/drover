// Package fake is an in-memory gh.Client for tests and for offline runs of
// the CLI (--fixture). It is state-based on purpose: scenarios are written as
// data (repos, merged PRs, Drover PRs), which a generated expectation mock
// would make harder to read.
package fake

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/martindekov/drover/internal/gh"
)

// Client is the in-memory gh.Client. Fill the exported maps and slices
// directly; it never touches the network.
type Client struct {
	Repos []gh.Repo
	// Topics maps a repo name to its topics. ListRepos filters on it.
	Topics map[string][]string
	// Files maps "repo@ref:path" (see FileKey) to content.
	Files map[string][]byte
	// Merged maps "repo@branch" to merged PRs, newest first.
	Merged map[string][]gh.MergedPR
	PRs    []gh.PR
	// Commits maps a repo name to the commits GetCommit can resolve, besides
	// the merge commits of Merged.
	Commits map[string][]gh.Commit
	// Checks maps "repo@ref" to the check runs of that commit or branch.
	Checks map[string][]gh.Check
	// Created and Updated record the write calls, in order (see write.go).
	Created []gh.NewPR
	Updated []string // "repo#number" of each UpdatePRBody call
	// Closed and Deleted record ClosePR ("repo#number: comment") and
	// DeleteBranch ("repo:branch") calls; Tags maps a repo to its tags.
	Closed, Deleted []string
	Tags            map[string][]string
}

// NewClient returns an empty Client.
func NewClient() *Client {
	return &Client{
		Topics:  map[string][]string{},
		Files:   map[string][]byte{},
		Merged:  map[string][]gh.MergedPR{},
		Checks:  map[string][]gh.Check{},
		Commits: map[string][]gh.Commit{},
		Tags:    map[string][]string{},
	}
}

// FileKey is the key used in Fake.Files.
func FileKey(repo, ref, path string) string { return repo + "@" + ref + ":" + path }

// AddRepo registers a repository with topics.
func (fake *Client) AddRepo(name, defaultBranch string, topics ...string) {
	fake.Repos = append(fake.Repos, gh.Repo{Name: name, DefaultBranch: defaultBranch})
	fake.Topics[name] = topics
}

// LoadDrover copies a checkout's .github/drover/ files (for example an
// e2e/repo-b mock) into the fake at ref, so tests reuse the mock repositories.
func (fake *Client) LoadDrover(repo, ref, dir string) error {
	for _, name := range []string{"release.md", "runbook.md"} {
		relativePath := filepath.Join(".github", "drover", name)
		content, err := os.ReadFile(filepath.Join(dir, relativePath))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		fake.Files[FileKey(repo, ref, filepath.ToSlash(relativePath))] = content
	}
	return nil
}

func (fake *Client) ListRepos(_ context.Context, topic string) ([]gh.Repo, error) {
	var repos []gh.Repo
	for _, repo := range fake.Repos {
		if slices.Contains(fake.Topics[repo.Name], topic) {
			repos = append(repos, repo)
		}
	}
	slices.SortFunc(repos, func(first, second gh.Repo) int { return cmp.Compare(first.Name, second.Name) })
	return repos, nil
}

func (fake *Client) GetFile(_ context.Context, repo, ref, path string) ([]byte, error) {
	content, ok := fake.Files[FileKey(repo, ref, path)]
	if !ok {
		return nil, fmt.Errorf("%s@%s:%s: %w", repo, ref, path, fs.ErrNotExist)
	}
	return content, nil
}

// GetCommit resolves a full sha or a unique prefix of one, among Commits and
// the merge commits of Merged.
func (fake *Client) GetCommit(_ context.Context, repo, ref string) (gh.Commit, error) {
	candidates := slices.Clone(fake.Commits[repo])
	for key, prs := range fake.Merged {
		if strings.HasPrefix(key, repo+"@") {
			for _, pr := range prs {
				candidates = append(candidates, gh.Commit{SHA: pr.MergeSHA, Title: pr.Title, Date: pr.MergedAt})
			}
		}
	}
	for _, commit := range candidates {
		if ref != "" && strings.HasPrefix(commit.SHA, ref) {
			return commit, nil
		}
	}
	return gh.Commit{}, fmt.Errorf("%s@%s: %w", repo, ref, fs.ErrNotExist)
}

func (fake *Client) ListMergedPRs(_ context.Context, repo, branch string, limit int) ([]gh.MergedPR, error) {
	prs := fake.Merged[repo+"@"+branch]
	if limit > 0 && len(prs) > limit {
		prs = prs[:limit]
	}
	return slices.Clone(prs), nil
}

func (fake *Client) SearchPRs(_ context.Context, label string) ([]gh.PR, error) {
	var prs []gh.PR
	for _, pr := range fake.PRs {
		if slices.Contains(pr.Labels, label) {
			prs = append(prs, pr)
		}
	}
	return prs, nil
}
