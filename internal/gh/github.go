package gh

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"slices"
	"strings"

	"github.com/google/go-github/v73/github"
)

// GitHub is the Client backed by the real GitHub API through a token (a PAT or
// a `gh` token for hack week; an App installation token is a later swap).
type GitHub struct {
	api    *github.Client
	owners []string
}

// NewGitHub returns a Client using the token. owners limits repository and PR
// searches to those users or organisations, so a topic search never wanders
// across all of GitHub; it must not be empty.
func NewGitHub(token string, owners []string) (*GitHub, error) {
	if len(owners) == 0 {
		return nil, errors.New("gh: at least one owner is required to scope searches")
	}
	return &GitHub{api: github.NewClient(nil).WithAuthToken(token), owners: owners}, nil
}

// pages collects every item of a paginated GitHub list. fetch loads the page
// that options currently points at; the response says whether more follow.
// enough (optional) ends the walk early once the collected items suffice.
func pages[Item any](options *github.ListOptions, fetch func() ([]Item, *github.Response, error), enough func([]Item) bool) ([]Item, error) {
	var all []Item
	for {
		items, response, err := fetch()
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if response.NextPage == 0 || (enough != nil && enough(all)) {
			return all, nil
		}
		options.Page = response.NextPage
	}
}

// ownerQuery is the search qualifier limiting results to the configured owners.
func (client *GitHub) ownerQuery() string {
	qualifiers := make([]string, 0, len(client.owners))
	for _, owner := range client.owners {
		qualifiers = append(qualifiers, "user:"+owner)
	}
	return strings.Join(qualifiers, " ")
}

func (client *GitHub) ListRepos(ctx context.Context, topic string) ([]Repo, error) {
	query := fmt.Sprintf("topic:%s %s", topic, client.ownerQuery())
	options := &github.SearchOptions{ListOptions: github.ListOptions{PerPage: 100}}

	repositories, err := pages(&options.ListOptions, func() ([]*github.Repository, *github.Response, error) {
		result, response, err := client.api.Search.Repositories(ctx, query, options)
		if err != nil {
			return nil, nil, err
		}
		return result.Repositories, response, nil
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("search repositories: %w", err)
	}

	repos := make([]Repo, 0, len(repositories))
	for _, repository := range repositories {
		repos = append(repos, Repo{Name: repository.GetFullName(), DefaultBranch: repository.GetDefaultBranch()})
	}
	return repos, nil
}

func (client *GitHub) GetFile(ctx context.Context, repo, ref, path string) ([]byte, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	file, _, _, err := client.api.Repositories.GetContents(ctx, owner, name, path,
		&github.RepositoryContentGetOptions{Ref: ref})

	var apiError *github.ErrorResponse
	if errors.As(err, &apiError) && apiError.Response.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s@%s:%s: %w", repo, ref, path, fs.ErrNotExist)
	}
	if err != nil {
		return nil, fmt.Errorf("get %s@%s:%s: %w", repo, ref, path, err)
	}
	if file == nil {
		return nil, fmt.Errorf("%s@%s:%s is a directory", repo, ref, path)
	}
	content, err := file.GetContent()
	if err != nil {
		return nil, err
	}
	return []byte(content), nil
}

func (client *GitHub) GetCommit(ctx context.Context, repo, ref string) (Commit, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return Commit{}, err
	}
	commit, _, err := client.api.Repositories.GetCommit(ctx, owner, name, ref, nil)

	var apiError *github.ErrorResponse
	if errors.As(err, &apiError) && (apiError.Response.StatusCode == http.StatusNotFound || apiError.Response.StatusCode == http.StatusUnprocessableEntity) {
		return Commit{}, fmt.Errorf("%s@%s: %w", repo, ref, fs.ErrNotExist)
	}
	if err != nil {
		return Commit{}, fmt.Errorf("get commit %s@%s: %w", repo, ref, err)
	}
	title, _, _ := strings.Cut(commit.GetCommit().GetMessage(), "\n")
	return Commit{SHA: commit.GetSHA(), Title: title, Date: commit.GetCommit().GetCommitter().GetDate().Time}, nil
}

func (client *GitHub) ListMergedPRs(ctx context.Context, repo, branch string, limit int) ([]MergedPR, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	options := &github.PullRequestListOptions{
		State: "closed", Base: branch, Sort: "updated", Direction: "desc",
		ListOptions: github.ListOptions{PerPage: 100},
	}

	// Closed PRs include ones closed without merging, so keep paging until
	// enough merged ones are in hand.
	closed, err := pages(&options.ListOptions, func() ([]*github.PullRequest, *github.Response, error) {
		return client.api.PullRequests.List(ctx, owner, name, options)
	}, func(all []*github.PullRequest) bool { return limit > 0 && countMerged(all) >= limit })
	if err != nil {
		return nil, fmt.Errorf("list PRs %s: %w", repo, err)
	}

	var merged []MergedPR
	for _, pull := range closed {
		if pull.MergedAt == nil {
			continue
		}
		files, err := client.prFiles(ctx, owner, name, pull.GetNumber())
		if err != nil {
			return nil, err
		}
		merged = append(merged, MergedPR{
			Number: pull.GetNumber(), Title: pull.GetTitle(), Branch: pull.GetBase().GetRef(),
			MergeSHA: pull.GetMergeCommitSHA(), MergedAt: pull.GetMergedAt().Time, Files: files,
		})
		if limit > 0 && len(merged) >= limit {
			break
		}
	}
	return merged, nil
}

func countMerged(pulls []*github.PullRequest) int {
	merged := 0
	for _, pull := range pulls {
		if pull.MergedAt != nil {
			merged++
		}
	}
	return merged
}

// prFiles lists the paths a pull request touched.
func (client *GitHub) prFiles(ctx context.Context, owner, name string, number int) ([]string, error) {
	options := &github.ListOptions{PerPage: 100}
	files, err := pages(options, func() ([]*github.CommitFile, *github.Response, error) {
		return client.api.PullRequests.ListFiles(ctx, owner, name, number, options)
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("list files of %s/%s#%d: %w", owner, name, number, err)
	}

	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.GetFilename())
	}
	return paths, nil
}

func (client *GitHub) SearchPRs(ctx context.Context, label string) ([]PR, error) {
	query := fmt.Sprintf("is:pr label:%q %s", label, client.ownerQuery())
	options := &github.SearchOptions{ListOptions: github.ListOptions{PerPage: 100}}

	issues, err := pages(&options.ListOptions, func() ([]*github.Issue, *github.Response, error) {
		result, response, err := client.api.Search.Issues(ctx, query, options)
		if err != nil {
			return nil, nil, err
		}
		return result.Issues, response, nil
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("search PRs: %w", err)
	}

	var prs []PR
	for _, issue := range issues {
		owner, name, ok := repoFromURL(issue.GetRepositoryURL())
		if !ok {
			continue
		}
		pull, _, err := client.api.PullRequests.Get(ctx, owner, name, issue.GetNumber())
		if err != nil {
			return nil, fmt.Errorf("get PR %s/%s#%d: %w", owner, name, issue.GetNumber(), err)
		}
		pr, err := client.toPR(ctx, owner, name, pull)
		if err != nil {
			return nil, err
		}
		prs = append(prs, pr)
	}
	return prs, nil
}

// toPR converts a GitHub pull request, looking up whether a human edited it
// (only worth an API call while it is open).
func (client *GitHub) toPR(ctx context.Context, owner, name string, pull *github.PullRequest) (PR, error) {
	pr := PR{
		Repo: owner + "/" + name, Number: pull.GetNumber(), URL: pull.GetHTMLURL(),
		State: pull.GetState(), Merged: pull.GetMerged(),
		Head: pull.GetHead().GetRef(), Base: pull.GetBase().GetRef(), Body: pull.GetBody(),
		Conflicted: pull.GetState() == "open" && pull.GetMergeableState() == "dirty",
	}
	for _, label := range pull.Labels {
		pr.Labels = append(pr.Labels, label.GetName())
	}
	if pr.State != "open" {
		return pr, nil
	}
	var err error
	if pr.Behind, err = client.behindBase(ctx, owner, name, pull); err != nil {
		return pr, err
	}
	pr.HumanEdited, err = client.humanEdited(ctx, owner, name, pull)
	return pr, err
}

// behindBase reports whether the base branch has commits the PR's head lacks.
// GitHub's mergeable_state only says "behind" when branch protection demands an
// up-to-date branch, so the commits are compared directly.
func (client *GitHub) behindBase(ctx context.Context, owner, name string, pull *github.PullRequest) (bool, error) {
	// Compare by head commit, not branch name: Drover branches contain slashes
	// (drover/<chain>/<branch>), which do not belong in a compare URL.
	comparison, _, err := client.api.Repositories.CompareCommits(ctx, owner, name,
		pull.GetBase().GetRef(), pull.GetHead().GetSHA(), nil)
	if err != nil {
		return false, fmt.Errorf("compare base and head of %s/%s#%d: %w", owner, name, pull.GetNumber(), err)
	}
	return comparison.GetBehindBy() > 0, nil
}

// humanEdited reports whether any commit on the PR was authored by someone
// other than whoever authored its first commit. The first commit is always
// Drover's, so this does not depend on which identity Drover commits as, and
// the PR author (the token's owner) is not the commit author.
func (client *GitHub) humanEdited(ctx context.Context, owner, name string, pull *github.PullRequest) (bool, error) {
	options := &github.ListOptions{PerPage: 100}
	commits, err := pages(options, func() ([]*github.RepositoryCommit, *github.Response, error) {
		return client.api.PullRequests.ListCommits(ctx, owner, name, pull.GetNumber(), options)
	}, nil)
	if err != nil {
		return false, fmt.Errorf("list commits of %s/%s#%d: %w", owner, name, pull.GetNumber(), err)
	}
	if len(commits) == 0 {
		return false, nil
	}
	droverEmail := commits[0].GetCommit().GetAuthor().GetEmail()
	return slices.ContainsFunc(commits, func(commit *github.RepositoryCommit) bool {
		return commit.GetCommit().GetAuthor().GetEmail() != droverEmail
	}), nil
}

func splitRepo(repo string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" {
		return "", "", fmt.Errorf("bad repository %q, want org/repo", repo)
	}
	return owner, name, nil
}

// repoFromURL extracts owner and name from an API repository URL such as
// https://api.github.com/repos/org/repo.
func repoFromURL(url string) (owner, name string, ok bool) {
	_, rest, found := strings.Cut(url, "/repos/")
	if !found {
		return "", "", false
	}
	owner, name, ok = strings.Cut(rest, "/")
	return owner, name, ok && owner != "" && name != ""
}
