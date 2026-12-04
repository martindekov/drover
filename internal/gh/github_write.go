package gh

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/go-github/v73/github"
)

// FindPR lists the pull requests whose head is the branch. The list endpoint
// is read straight from the database, unlike search, so a PR opened seconds
// ago is found.
func (client *GitHub) FindPR(ctx context.Context, repo, head string) (*PR, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	listed, _, err := client.api.PullRequests.List(ctx, owner, name, &github.PullRequestListOptions{
		State: "all", Head: owner + ":" + head, ListOptions: github.ListOptions{PerPage: 1},
	})
	if err != nil {
		return nil, fmt.Errorf("find PR of %s:%s: %w", repo, head, err)
	}
	if len(listed) == 0 {
		return nil, nil
	}
	// The list omits mergeable_state and the merged flag, so read the PR itself.
	pull, _, err := client.api.PullRequests.Get(ctx, owner, name, listed[0].GetNumber())
	if err != nil {
		return nil, fmt.Errorf("get PR %s#%d: %w", repo, listed[0].GetNumber(), err)
	}
	pr, err := client.toPR(ctx, owner, name, pull)
	return &pr, err
}

func (client *GitHub) CreatePR(ctx context.Context, request NewPR) (PR, error) {
	owner, name, err := splitRepo(request.Repo)
	if err != nil {
		return PR{}, err
	}
	pull, _, err := client.api.PullRequests.Create(ctx, owner, name, &github.NewPullRequest{
		Title: &request.Title, Body: &request.Body, Head: &request.Head, Base: &request.Base,
	})
	if err != nil {
		return PR{}, fmt.Errorf("create PR in %s: %w", request.Repo, err)
	}
	if err := client.AddLabels(ctx, request.Repo, pull.GetNumber(), request.Labels); err != nil {
		return PR{}, err
	}
	return PR{
		Repo: request.Repo, Number: pull.GetNumber(), URL: pull.GetHTMLURL(), State: "open",
		Head: request.Head, Base: request.Base, Body: request.Body, Labels: request.Labels,
	}, nil
}

func (client *GitHub) UpdatePRBody(ctx context.Context, repo string, number int, body string) error {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return err
	}
	if _, _, err := client.api.PullRequests.Edit(ctx, owner, name, number, &github.PullRequest{Body: &body}); err != nil {
		return fmt.Errorf("update body of %s#%d: %w", repo, number, err)
	}
	return nil
}

func (client *GitHub) AddLabels(ctx context.Context, repo string, number int, labels []string) error {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return err
	}
	if _, _, err := client.api.Issues.AddLabelsToIssue(ctx, owner, name, number, labels); err != nil {
		return fmt.Errorf("label %s#%d: %w", repo, number, err)
	}
	return nil
}

func (client *GitHub) ListChecks(ctx context.Context, repo, ref string) ([]Check, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	options := &github.ListCheckRunsOptions{ListOptions: github.ListOptions{PerPage: 100}}
	runs, err := pages(&options.ListOptions, func() ([]*github.CheckRun, *github.Response, error) {
		result, response, err := client.api.Checks.ListCheckRunsForRef(ctx, owner, name, ref, options)
		if err != nil {
			return nil, nil, err
		}
		return result.CheckRuns, response, nil
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("list checks of %s@%s: %w", repo, ref, err)
	}
	checks := make([]Check, 0, len(runs))
	for _, run := range runs {
		checks = append(checks, Check{Name: run.GetName(), Status: run.GetStatus(), Conclusion: run.GetConclusion()})
	}
	return checks, nil
}

func (client *GitHub) ClosePR(ctx context.Context, repo string, number int, comment string) error {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return err
	}
	if _, _, err := client.api.Issues.CreateComment(ctx, owner, name, number, &github.IssueComment{Body: &comment}); err != nil {
		return fmt.Errorf("comment on %s#%d: %w", repo, number, err)
	}
	closed := "closed"
	if _, _, err := client.api.PullRequests.Edit(ctx, owner, name, number, &github.PullRequest{State: &closed}); err != nil {
		return fmt.Errorf("close %s#%d: %w", repo, number, err)
	}
	return nil
}

func (client *GitHub) DeleteBranch(ctx context.Context, repo, branch string) error {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return err
	}
	_, err = client.api.Git.DeleteRef(ctx, owner, name, "heads/"+branch)
	if hasStatus(err, http.StatusNotFound, http.StatusUnprocessableEntity) {
		return nil // already gone
	}
	if err != nil {
		return fmt.Errorf("delete branch %s:%s: %w", repo, branch, err)
	}
	return nil
}

func (client *GitHub) ListTags(ctx context.Context, repo, prefix string) ([]string, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	refs, _, err := client.api.Git.ListMatchingRefs(ctx, owner, name, &github.ReferenceListOptions{
		Ref: "tags/" + prefix, ListOptions: github.ListOptions{PerPage: 100},
	})
	if hasStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list tags of %s: %w", repo, err)
	}
	tags := make([]string, 0, len(refs))
	for _, ref := range refs {
		tags = append(tags, strings.TrimPrefix(ref.GetRef(), "refs/tags/"))
	}
	return tags, nil
}

func (client *GitHub) CreateTag(ctx context.Context, repo, name, sha string) error {
	owner, name2, err := splitRepo(repo)
	if err != nil {
		return err
	}
	_, _, err = client.api.Git.CreateRef(ctx, owner, name2, &github.Reference{
		Ref: github.Ptr("refs/tags/" + name), Object: &github.GitObject{SHA: &sha},
	})
	if hasStatus(err, http.StatusUnprocessableEntity) {
		return nil // "Reference already exists"
	}
	if err != nil {
		return fmt.Errorf("create tag %s on %s: %w", name, repo, err)
	}
	return nil
}

// hasStatus reports whether err is a GitHub API error with one of the statuses.
func hasStatus(err error, statuses ...int) bool {
	var apiError *github.ErrorResponse
	return errors.As(err, &apiError) && slices.Contains(statuses, apiError.Response.StatusCode)
}
