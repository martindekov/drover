package discover

import (
	"context"
	"testing"
	"time"

	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/gh/fake"
	"github.com/martindekov/drover/internal/marker"
)

const e2eDir = "../../e2e"

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// scenario builds a fake GitHub from the e2e mock repositories: repo-a, repo-b
// and repo-c enrolled, with contracts on their default branches.
func scenario(t *testing.T) *fake.Client {
	t.Helper()
	client := fake.NewClient()
	for _, name := range []string{"repo-a", "repo-b", "repo-c"} {
		client.AddRepo("org/"+name, "master", "drover")
		if err := client.LoadDrover("org/"+name, "master", e2eDir+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	return client
}

func discoverAll(t *testing.T, client *fake.Client) *Observed {
	t.Helper()
	observed, err := Discover(context.Background(), client, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return observed
}

func TestEnrolmentByTopic(t *testing.T) {
	client := scenario(t)
	client.AddRepo("org/other", "master") // no drover topic
	observed := discoverAll(t, client)
	if got := observed.RepoNames(); len(got) != 3 || got[0] != "org/repo-a" {
		t.Fatalf("repos = %v", got)
	}
}

func TestRepoWithoutReleaseMd(t *testing.T) {
	client := scenario(t)
	client.AddRepo("org/bare", "master", "drover")
	observed := discoverAll(t, client)
	state := observed.Repos["org/bare"]
	if state == nil || state.Release != nil || state.Problem == "" {
		t.Fatalf("bare repo state = %+v", state)
	}
}

func TestBrokenReleaseMdDoesNotStopThePass(t *testing.T) {
	client := scenario(t)
	client.AddRepo("org/broken", "master", "drover")
	client.Files[fake.FileKey("org/broken", "master", ReleasePath)] = []byte("---\ndrover: v9\n---\n")
	observed := discoverAll(t, client)
	if state := observed.Repos["org/broken"]; state.Release != nil || state.Problem == "" {
		t.Fatalf("broken repo state = %+v", state)
	}
	if observed.Repos["org/repo-a"].Release == nil {
		t.Fatal("healthy repo lost")
	}
}

func TestEventMatchingByPathsAndBranches(t *testing.T) {
	client := scenario(t)
	client.Merged["org/repo-a@master"] = []gh.MergedPR{
		{Number: 12, MergeSHA: "bbb", MergedAt: t0.Add(time.Hour), Files: []string{"charts/component-a/values.yaml"}},
		{Number: 11, MergeSHA: "aaa", MergedAt: t0, Files: []string{"README.md"}}, // no path match
	}
	// repo-b only releases from "release"; a merge to master is not an event.
	client.Merged["org/repo-b@master"] = []gh.MergedPR{
		{Number: 5, MergeSHA: "ccc", MergedAt: t0, Files: []string{"charts/component-a/Chart.yaml"}},
	}
	client.Merged["org/repo-b@release"] = []gh.MergedPR{
		{Number: 6, MergeSHA: "ddd", MergedAt: t0.Add(2 * time.Hour), Files: []string{"charts/component-a/Chart.yaml"}},
	}
	observed := discoverAll(t, client)
	if len(observed.Events) != 2 {
		t.Fatalf("events = %+v", observed.Events)
	}
	first, second := observed.Events[0], observed.Events[1] // oldest first
	if first.Repo != "org/repo-a" || first.SHA != "bbb" || first.PR != 12 {
		t.Fatalf("first event = %+v", first)
	}
	if second.Repo != "org/repo-b" || second.Branch != "release" || second.SHA != "ddd" {
		t.Fatalf("second event = %+v", second)
	}
	if first.ChainID != marker.ChainID("org/repo-a", "component-a", "bbb") {
		t.Fatalf("chain id = %s", first.ChainID)
	}
}

func TestTerminalComponentReleasesNothing(t *testing.T) {
	client := scenario(t)
	client.Merged["org/repo-c@master"] = []gh.MergedPR{{Number: 1, MergeSHA: "x", Files: []string{"anything"}}}
	if observed := discoverAll(t, client); len(observed.Events) != 0 {
		t.Fatalf("events = %+v", observed.Events)
	}
}

func droverPR(repo string, number int, prMarker marker.Marker, state string, merged bool) gh.PR {
	return gh.PR{Repo: repo, Number: number, State: state, Merged: merged, Labels: []string{"drover"}, Body: "Bump.\n\n" + prMarker.Encode()}
}

func TestInFlightPRMatchedToChainByMarker(t *testing.T) {
	client := scenario(t)
	client.Merged["org/repo-a@master"] = []gh.MergedPR{
		{Number: 12, MergeSHA: "bbb", MergedAt: t0, Files: []string{"charts/component-a/x"}},
	}
	chain := marker.ChainID("org/repo-a", "component-a", "bbb")
	client.PRs = []gh.PR{
		droverPR("org/repo-b", 7, marker.Marker{V: 1, Chain: chain, Origin: "org/repo-a@bbb", Hop: "org/repo-b@master", Attempt: 1}, "open", false),
		// A foreign PR with no label is never returned.
		{Repo: "org/repo-b", Number: 8, State: "open", Body: "unrelated"},
	}
	observed := discoverAll(t, client)
	if len(observed.PRs) != 1 || observed.PRs[0].Marker == nil {
		t.Fatalf("PRs = %+v", observed.PRs)
	}
	if !observed.ChainStarted(chain) || observed.ChainStarted("000000000000") {
		t.Fatal("ChainStarted wrong")
	}
	hops := observed.Hops(observed.Events[0])
	if len(hops) != 2 {
		t.Fatalf("hops = %+v", hops)
	}
	// repo-b master has a PR; repo-b release does not yet.
	if hops[0].Branch != "master" || hops[0].PR == nil || hops[0].PR.Number != 7 {
		t.Fatalf("master hop = %+v", hops[0])
	}
	if hops[1].Branch != "release" || hops[1].PR != nil {
		t.Fatalf("release hop = %+v", hops[1])
	}
}

func TestLabelledPRWithBadMarkerIsKeptAsProblem(t *testing.T) {
	client := scenario(t)
	client.PRs = []gh.PR{
		{Repo: "org/repo-b", Number: 3, State: "open", Labels: []string{"drover"}, Body: "no marker here"},
	}
	observed := discoverAll(t, client)
	if len(observed.PRs) != 1 || observed.PRs[0].Marker != nil || observed.PRs[0].Problem == nil {
		t.Fatalf("PRs = %+v", observed.PRs)
	}
}

func TestHopsBrokenEdgeWhenTargetDoesNotAdopt(t *testing.T) {
	client := scenario(t)
	// repo-b stops adopting repo-a: the edge repo-a -> repo-b is one-sided.
	client.Files[fake.FileKey("org/repo-b", "master", ReleasePath)] = []byte(`---
drover: v1
components:
  - name: component-a
    paths: [charts/component-a/**]
    trigger: merge
    branches: [release]
---
`)
	client.Merged["org/repo-a@master"] = []gh.MergedPR{
		{Number: 12, MergeSHA: "bbb", MergedAt: t0, Files: []string{"charts/component-a/x"}},
	}
	observed := discoverAll(t, client)
	hops := observed.Hops(observed.Events[0])
	if len(hops) != 1 || hops[0].Edge.Allowed || hops[0].Edge.Reason == "" || hops[0].Branch != "" {
		t.Fatalf("hops = %+v", hops)
	}
}
