package fake

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/martindekov/drover/internal/gh"
)

// The write methods change the in-memory PRs, so a test can run a hop and then
// read the result back through the same fake. Created and Updated also record
// each call in order, which is how tests assert what was written.

func (fake *Client) FindPR(_ context.Context, repo, head string) (*gh.PR, error) {
	for _, pr := range fake.PRs {
		if pr.Repo == repo && pr.Head == head {
			return &pr, nil
		}
	}
	return nil, nil
}

func (fake *Client) CreatePR(_ context.Context, request gh.NewPR) (gh.PR, error) {
	pr := gh.PR{
		Repo: request.Repo, Number: fake.nextNumber(request.Repo), State: "open",
		Head: request.Head, Base: request.Base, Body: request.Body, Labels: slices.Clone(request.Labels),
	}
	pr.URL = fmt.Sprintf("https://example.org/%s/pull/%d", pr.Repo, pr.Number)
	fake.PRs = append(fake.PRs, pr)
	fake.Created = append(fake.Created, request)
	return pr, nil
}

func (fake *Client) UpdatePRBody(_ context.Context, repo string, number int, body string) error {
	pr, err := fake.pr(repo, number)
	if err != nil {
		return err
	}
	pr.Body = body
	fake.Updated = append(fake.Updated, repo+"#"+fmt.Sprint(number))
	return nil
}

func (fake *Client) AddLabels(_ context.Context, repo string, number int, labels []string) error {
	pr, err := fake.pr(repo, number)
	if err != nil {
		return err
	}
	for _, label := range labels {
		if !slices.Contains(pr.Labels, label) {
			pr.Labels = append(pr.Labels, label)
		}
	}
	return nil
}

func (fake *Client) ListChecks(_ context.Context, repo, ref string) ([]gh.Check, error) {
	return slices.Clone(fake.Checks[repo+"@"+ref]), nil
}

func (fake *Client) pr(repo string, number int) (*gh.PR, error) {
	for index := range fake.PRs {
		if fake.PRs[index].Repo == repo && fake.PRs[index].Number == number {
			return &fake.PRs[index], nil
		}
	}
	return nil, fmt.Errorf("no PR %s#%d in the fake", repo, number)
}

// nextNumber is one more than the highest PR number seen in the repository.
func (fake *Client) nextNumber(repo string) int {
	highest := 0
	for _, pr := range fake.PRs {
		if pr.Repo == repo {
			highest = max(highest, pr.Number)
		}
	}
	return highest + 1
}

func (fake *Client) ClosePR(_ context.Context, repo string, number int, comment string) error {
	pr, err := fake.pr(repo, number)
	if err != nil {
		return err
	}
	pr.State = "closed"
	fake.Closed = append(fake.Closed, repo+"#"+fmt.Sprint(number)+": "+comment)
	return nil
}

func (fake *Client) DeleteBranch(_ context.Context, repo, branch string) error {
	fake.Deleted = append(fake.Deleted, repo+":"+branch)
	return nil
}

func (fake *Client) ListTags(_ context.Context, repo, prefix string) ([]string, error) {
	var tags []string
	for _, tag := range fake.Tags[repo] {
		if strings.HasPrefix(tag, prefix) {
			tags = append(tags, tag)
		}
	}
	return tags, nil
}

func (fake *Client) CreateTag(_ context.Context, repo, name, _ string) error {
	if !slices.Contains(fake.Tags[repo], name) {
		fake.Tags[repo] = append(fake.Tags[repo], name)
	}
	return nil
}
