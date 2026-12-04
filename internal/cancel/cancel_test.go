package cancel

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/martindekov/drover/internal/discover"
	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/gh/fake"
	"github.com/martindekov/drover/internal/marker"
)

const e2eDir = "../../e2e"

func world(t *testing.T) (*fake.Client, string) {
	t.Helper()
	client := fake.NewClient()
	for _, name := range []string{"repo-a", "repo-b", "repo-c"} {
		client.AddRepo("org/"+name, "master", "drover")
		if err := client.LoadDrover("org/"+name, "master", e2eDir+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	client.Merged["org/repo-a@master"] = []gh.MergedPR{{Number: 5, Title: "Change", Branch: "master", MergeSHA: "abc1234",
		Files: []string{"charts/component-a/values.yaml"}}}
	return client, marker.ChainID("org/repo-a", "component-a", "abc1234")
}

func observe(t *testing.T, client *fake.Client) *discover.Observed {
	t.Helper()
	observed, err := discover.Discover(context.Background(), client, discover.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return observed
}

func droverPR(chain string, number int, hop string) gh.PR {
	branch := marker.BranchName(chain, "master")
	return gh.PR{Repo: "org/repo-b", Number: number, State: "open", Labels: []string{"drover"}, Head: branch,
		Body: marker.Marker{V: 1, Chain: chain, Origin: "org/repo-a@abc1234", Hop: hop, Attempt: 1, Component: "component-a"}.Encode()}
}

func TestCancelNotStartedChainTagsTheOrigin(t *testing.T) {
	client, chain := world(t)
	report, err := Chain(context.Background(), client, observe(t, client), chain, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(client.Tags["org/repo-a"], discover.CancelledTagPrefix+chain) || len(client.Closed) != 0 {
		t.Errorf("tags = %v, closed = %v, report = %+v", client.Tags, client.Closed, report)
	}
	// The chain is now gone from the next snapshot and cannot be released.
	observed := observe(t, client)
	for _, event := range observed.Events {
		if event.ChainID == chain {
			t.Error("a cancelled chain still has an event")
		}
	}
	_, err = discover.ReleaseEvent(context.Background(), client, observed, discover.ReleaseRequest{Repo: "org/repo-a", Ref: "abc1234", Base: "abc1234"})
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Errorf("release of a cancelled chain: %v", err)
	}
}

func TestCancelStartedChainClosesOpenPRsAndKeepsMergedOnes(t *testing.T) {
	client, chain := world(t)
	open, merged := droverPR(chain, 1, "org/repo-b@master"), droverPR(chain, 2, "org/repo-b@release")
	merged.State, merged.Merged, merged.Head = "closed", true, marker.BranchName(chain, "release")
	client.PRs = append(client.PRs, open, merged)

	report, err := Chain(context.Background(), client, observe(t, client), chain, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(client.Closed) != 1 || !strings.HasPrefix(client.Closed[0], "org/repo-b#1:") {
		t.Errorf("closed = %v", client.Closed)
	}
	if want := []string{"org/repo-b:" + marker.BranchName(chain, "master")}; !slices.Equal(client.Deleted, want) {
		t.Errorf("deleted = %v, want %v", client.Deleted, want)
	}
	if !strings.Contains(strings.Join(report.Steps, "\n"), "merged, left as it is") {
		t.Errorf("steps = %v", report.Steps)
	}
}

func TestCancelTwiceIsHarmlessAndDryRunChangesNothing(t *testing.T) {
	client, chain := world(t)
	if _, err := Chain(context.Background(), client, observe(t, client), chain, true); err != nil || len(client.Tags["org/repo-a"]) != 0 {
		t.Fatalf("dry run changed something: %v %v", err, client.Tags)
	}
	for range 2 {
		if _, err := Chain(context.Background(), client, observe(t, client), chain, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(client.Tags["org/repo-a"]) != 1 {
		t.Errorf("tags = %v", client.Tags)
	}
}

func TestCancelUnknownChainIsAnError(t *testing.T) {
	client, _ := world(t)
	if _, err := Chain(context.Background(), client, observe(t, client), "000000000000", false); err == nil {
		t.Fatal("no error for an unknown chain")
	}
}
