package gh

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/go-github/v73/github"
	"github.com/migueleliasweb/go-github-mock/src/mock"
)

// newTestClient is a GitHub client whose API calls are answered by the mock
// backend. Any request the test did not mock fails, so the tests also pin which
// calls are made.
func newTestClient(options ...mock.MockBackendOption) *GitHub {
	return &GitHub{api: github.NewClient(mock.NewMockedHTTPClient(options...)), owners: []string{"org"}}
}

func TestNewGitHubNeedsOwners(t *testing.T) {
	if _, err := NewGitHub("token", nil); err == nil {
		t.Fatal("expected an error without owners")
	}
}

func TestListRepos(t *testing.T) {
	client := newTestClient(mock.WithRequestMatch(mock.GetSearchRepositories, github.RepositoriesSearchResult{
		Repositories: []*github.Repository{
			{FullName: github.Ptr("org/repo-a"), DefaultBranch: github.Ptr("master")},
			{FullName: github.Ptr("org/repo-b"), DefaultBranch: github.Ptr("main")},
		},
	}))

	repos, err := client.ListRepos(context.Background(), "drover")

	want := []Repo{{Name: "org/repo-a", DefaultBranch: "master"}, {Name: "org/repo-b", DefaultBranch: "main"}}
	if err != nil || !reflect.DeepEqual(repos, want) {
		t.Fatalf("got %+v, %v", repos, err)
	}
}

func TestListReposFollowsPages(t *testing.T) {
	client := newTestClient(mock.WithRequestMatchPages(mock.GetSearchRepositories,
		github.RepositoriesSearchResult{Repositories: []*github.Repository{{FullName: github.Ptr("org/first")}}},
		github.RepositoriesSearchResult{Repositories: []*github.Repository{{FullName: github.Ptr("org/second")}}},
	))

	repos, err := client.ListRepos(context.Background(), "drover")

	if err != nil || len(repos) != 2 || repos[1].Name != "org/second" {
		t.Fatalf("got %+v, %v", repos, err)
	}
}

func TestGetFile(t *testing.T) {
	client := newTestClient(mock.WithRequestMatch(mock.GetReposContentsByOwnerByRepoByPath,
		github.RepositoryContent{Content: github.Ptr("hello")}))

	content, err := client.GetFile(context.Background(), "org/repo-a", "master", "release.md")

	if err != nil || string(content) != "hello" {
		t.Fatalf("got %q, %v", content, err)
	}
}

func TestGetFileNotFound(t *testing.T) {
	client := newTestClient(mock.WithRequestMatchHandler(mock.GetReposContentsByOwnerByRepoByPath,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			mock.WriteError(w, http.StatusNotFound, "Not Found")
		})))

	_, err := client.GetFile(context.Background(), "org/repo-a", "master", "release.md")

	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("got %v, want fs.ErrNotExist", err)
	}
}

func TestGetFileRejectsBadRepoName(t *testing.T) {
	if _, err := newTestClient().GetFile(context.Background(), "no-slash", "master", "x"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestListMergedPRs(t *testing.T) {
	mergedAt := github.Timestamp{Time: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	client := newTestClient(
		mock.WithRequestMatch(mock.GetReposPullsByOwnerByRepo, []*github.PullRequest{
			{Number: github.Ptr(3), Title: github.Ptr("closed unmerged")},
			{Number: github.Ptr(2), Title: github.Ptr("second"), MergedAt: &mergedAt,
				MergeCommitSHA: github.Ptr("bbb"), Base: &github.PullRequestBranch{Ref: github.Ptr("master")}},
			{Number: github.Ptr(1), Title: github.Ptr("first"), MergedAt: &mergedAt,
				MergeCommitSHA: github.Ptr("aaa"), Base: &github.PullRequestBranch{Ref: github.Ptr("master")}},
		}),
		mock.WithRequestMatch(mock.GetReposPullsFilesByOwnerByRepoByPullNumber, []*github.CommitFile{
			{Filename: github.Ptr("charts/component-a/values.yaml")},
		}),
	)

	merged, err := client.ListMergedPRs(context.Background(), "org/repo-a", "master", 1)

	// The unmerged PR is skipped and the limit applies to merged ones.
	if err != nil || len(merged) != 1 {
		t.Fatalf("got %+v, %v", merged, err)
	}
	want := MergedPR{
		Number: 2, Title: "second", Branch: "master", MergeSHA: "bbb", MergedAt: mergedAt.Time,
		Files: []string{"charts/component-a/values.yaml"},
	}
	if !reflect.DeepEqual(merged[0], want) {
		t.Fatalf("got %+v, want %+v", merged[0], want)
	}
}

func searchResultFor(number int) github.IssuesSearchResult {
	return github.IssuesSearchResult{Issues: []*github.Issue{{
		Number:        github.Ptr(number),
		RepositoryURL: github.Ptr("https://api.github.com/repos/org/repo-b"),
	}}}
}

func TestSearchPRsOpenPR(t *testing.T) {
	client := newTestClient(
		mock.WithRequestMatch(mock.GetSearchIssues, searchResultFor(7)),
		mock.WithRequestMatch(mock.GetReposPullsByOwnerByRepoByPullNumber, github.PullRequest{
			Number: github.Ptr(7), State: github.Ptr("open"), Body: github.Ptr("body"),
			MergeableState: github.Ptr("dirty"),
			User:           &github.User{Login: github.Ptr("drover-bot")},
			Head:           &github.PullRequestBranch{Ref: github.Ptr("drover/abc/master"), SHA: github.Ptr("deadbeef")},
			Base:           &github.PullRequestBranch{Ref: github.Ptr("master")},
			Labels:         []*github.Label{{Name: github.Ptr("drover")}},
		}),
		mock.WithRequestMatch(mock.GetReposCompareByOwnerByRepoByBasehead, github.CommitsComparison{BehindBy: github.Ptr(2)}),
		mock.WithRequestMatch(mock.GetReposPullsCommitsByOwnerByRepoByPullNumber, []*github.RepositoryCommit{
			{Commit: &github.Commit{Author: &github.CommitAuthor{Email: github.Ptr("drover@drover.invalid")}}},
			{Commit: &github.Commit{Author: &github.CommitAuthor{Email: github.Ptr("person@example.org")}}},
		}),
	)

	prs, err := client.SearchPRs(context.Background(), "drover")

	if err != nil || len(prs) != 1 {
		t.Fatalf("got %+v, %v", prs, err)
	}
	pr := prs[0]
	if pr.Repo != "org/repo-b" || pr.Number != 7 || pr.State != "open" || pr.Body != "body" ||
		pr.Head != "drover/abc/master" || pr.Base != "master" || !reflect.DeepEqual(pr.Labels, []string{"drover"}) {
		t.Fatalf("wrong basics: %+v", pr)
	}
	if !pr.Conflicted || !pr.Behind || !pr.HumanEdited {
		t.Fatalf("flags: conflicted=%v behind=%v humanEdited=%v", pr.Conflicted, pr.Behind, pr.HumanEdited)
	}
}

// A merged PR needs no behind or commit lookups; the mock fails any call it was
// not given, so this also checks that none are made.
func TestSearchPRsMergedPRIsNotInspected(t *testing.T) {
	client := newTestClient(
		mock.WithRequestMatch(mock.GetSearchIssues, searchResultFor(8)),
		mock.WithRequestMatch(mock.GetReposPullsByOwnerByRepoByPullNumber, github.PullRequest{
			Number: github.Ptr(8), State: github.Ptr("closed"), Merged: github.Ptr(true),
		}),
	)

	prs, err := client.SearchPRs(context.Background(), "drover")

	if err != nil || len(prs) != 1 || !prs[0].Merged || prs[0].Conflicted || prs[0].Behind || prs[0].HumanEdited {
		t.Fatalf("got %+v, %v", prs, err)
	}
}

func TestFindPRNone(t *testing.T) {
	client := newTestClient(mock.WithRequestMatch(mock.GetReposPullsByOwnerByRepo, []*github.PullRequest{}))

	pr, err := client.FindPR(context.Background(), "org/repo-b", "drover/abc/master")

	if err != nil || pr != nil {
		t.Fatalf("got %+v, %v", pr, err)
	}
}

func TestFindPRFound(t *testing.T) {
	client := newTestClient(
		mock.WithRequestMatch(mock.GetReposPullsByOwnerByRepo, []*github.PullRequest{{Number: github.Ptr(4)}}),
		mock.WithRequestMatch(mock.GetReposPullsByOwnerByRepoByPullNumber, github.PullRequest{
			Number: github.Ptr(4), State: github.Ptr("closed"), Merged: github.Ptr(true),
			Head: &github.PullRequestBranch{Ref: github.Ptr("drover/abc/master")},
		}),
	)

	pr, err := client.FindPR(context.Background(), "org/repo-b", "drover/abc/master")

	if err != nil || pr == nil || pr.Number != 4 || !pr.Merged || pr.Repo != "org/repo-b" {
		t.Fatalf("got %+v, %v", pr, err)
	}
}

func TestCreatePRAddsLabels(t *testing.T) {
	client := newTestClient(
		mock.WithRequestMatch(mock.PostReposPullsByOwnerByRepo, github.PullRequest{
			Number: github.Ptr(9), HTMLURL: github.Ptr("https://github.com/org/repo-b/pull/9"),
		}),
		mock.WithRequestMatch(mock.PostReposIssuesLabelsByOwnerByRepoByIssueNumber, []*github.Label{{Name: github.Ptr("drover")}}),
	)

	pr, err := client.CreatePR(context.Background(), NewPR{
		Repo: "org/repo-b", Title: "t", Body: "b", Head: "drover/abc/master", Base: "master", Labels: []string{"drover"},
	})

	if err != nil || pr.Number != 9 || pr.URL == "" || pr.State != "open" || !reflect.DeepEqual(pr.Labels, []string{"drover"}) {
		t.Fatalf("got %+v, %v", pr, err)
	}
}

func TestUpdatePRBodyAndAddLabels(t *testing.T) {
	client := newTestClient(
		mock.WithRequestMatch(mock.PatchReposPullsByOwnerByRepoByPullNumber, github.PullRequest{}),
		mock.WithRequestMatch(mock.PostReposIssuesLabelsByOwnerByRepoByIssueNumber, []*github.Label{}),
	)

	if err := client.UpdatePRBody(context.Background(), "org/repo-b", 9, "new"); err != nil {
		t.Fatal(err)
	}
	if err := client.AddLabels(context.Background(), "org/repo-b", 9, []string{"drover:needs-human"}); err != nil {
		t.Fatal(err)
	}
}

func TestListChecks(t *testing.T) {
	client := newTestClient(mock.WithRequestMatch(mock.GetReposCommitsCheckRunsByOwnerByRepoByRef, github.ListCheckRunsResults{
		CheckRuns: []*github.CheckRun{
			{Name: github.Ptr("integration"), Status: github.Ptr("completed"), Conclusion: github.Ptr("failure")},
			{Name: github.Ptr("image-build"), Status: github.Ptr("in_progress")},
		},
	}))

	checks, err := client.ListChecks(context.Background(), "org/repo-b", "abc123")

	want := []Check{{Name: "integration", Status: "completed", Conclusion: "failure"}, {Name: "image-build", Status: "in_progress"}}
	if err != nil || !reflect.DeepEqual(checks, want) {
		t.Fatalf("got %+v, %v", checks, err)
	}
}
