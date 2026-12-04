package reconcile

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/martindekov/drover/internal/discover"
	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/gh/fake"
	"github.com/martindekov/drover/internal/marker"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// world builds a fake GitHub from the e2e mock repositories (repo-a ->
// repo-b -> repo-c) with no activity yet.
func world(t *testing.T) *fake.Client {
	t.Helper()
	client := fake.NewClient()
	for _, name := range []string{"repo-a", "repo-b", "repo-c"} {
		client.AddRepo("org/"+name, "master", "drover")
		if err := client.LoadDrover("org/"+name, "master", "../../e2e/"+name); err != nil {
			t.Fatal(err)
		}
	}
	return client
}

// mergeA adds a merge in repo-a that counts as a release of component-a.
func mergeA(client *fake.Client, number int, sha string, mergedAt time.Time) {
	client.Merged["org/repo-a@master"] = append([]gh.MergedPR{
		{Number: number, MergeSHA: sha, MergedAt: mergedAt, Files: []string{"charts/component-a/values.yaml"}},
	}, client.Merged["org/repo-a@master"]...)
}

// reachChainA records that component-a's chain for sha already ran to completion:
// merged PRs on both target branches. It becomes the cursor, so later events are
// "new work" (without any chain, only the newest event would be).
func reachChainA(client *fake.Client, number int, sha string, mergedAt time.Time) {
	mergeA(client, number, sha, mergedAt)
	for index, hop := range []string{"org/repo-b@master", "org/repo-b@release"} {
		pr := droverPR(500+number*10+index, sha, hop, 1)
		pr.Merged, pr.State = true, "closed"
		client.PRs = append(client.PRs, pr)
	}
}

func chainA(sha string) string { return marker.ChainID("org/repo-a", "component-a", sha) }

// droverPR builds an open Drover PR for a chain originating in repo-a at sha.
func droverPR(number int, sha, hop string, attempt int) gh.PR {
	prMarker := marker.Marker{
		V: 1, Chain: chainA(sha), Origin: "org/repo-a@" + sha, Component: "component-a",
		Hop: hop, Attempt: attempt,
	}
	repo, _ := prMarker.HopRepoBranch()
	return gh.PR{Repo: repo, Number: number, State: "open", Labels: []string{"drover"}, Body: prMarker.Encode()}
}

func reconcileFake(t *testing.T, client *fake.Client, config Config) []Action {
	t.Helper()
	observed, err := discover.Discover(context.Background(), client, discover.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return Reconcile(observed, config)
}

// summaries renders actions as "kind repo@branch" without reasons, for compact
// comparison.
func summaries(actions []Action) []string {
	var lines []string
	for _, action := range actions {
		line := string(action.Kind) + " " + action.Repo
		if action.Branch != "" {
			line += "@" + action.Branch
		}
		lines = append(lines, line)
	}
	return lines
}

func wantSummaries(t *testing.T, actions []Action, want ...string) {
	t.Helper()
	if got := summaries(actions); !reflect.DeepEqual(got, want) {
		t.Fatalf("actions:\n got  %q\n want %q\n%v", got, want, actions)
	}
}

func TestFreshEventStartsBothHops(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)

	actions := reconcileFake(t, client, Config{})

	wantSummaries(t, actions, "start-hop org/repo-b@master", "start-hop org/repo-b@release")
	for _, action := range actions {
		if action.Attempt != 1 || action.Chain != chainA("aaa") || len(action.Includes) != 0 {
			t.Fatalf("bad action %+v", action)
		}
	}
}

func TestOpenHealthyPRsAreLeftAlone(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)
	client.PRs = []gh.PR{droverPR(7, "aaa", "org/repo-b@master", 1), droverPR(8, "aaa", "org/repo-b@release", 1)}

	wantSummaries(t, reconcileFake(t, client, Config{}), "noop org/repo-b@master", "noop org/repo-b@release")
}

func TestOnlyMissingHopIsStarted(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)
	client.PRs = []gh.PR{droverPR(7, "aaa", "org/repo-b@master", 1)}

	wantSummaries(t, reconcileFake(t, client, Config{}), "noop org/repo-b@master", "start-hop org/repo-b@release")
}

// Executing the actions and running again must decide nothing new.
func TestIdempotentAfterExecution(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)
	for _, action := range reconcileFake(t, client, Config{}) {
		if action.Kind == StartHop {
			hop := action.Repo + "@" + action.Branch
			client.PRs = append(client.PRs, droverPR(100+len(client.PRs), "aaa", hop, action.Attempt))
		}
	}

	for _, action := range reconcileFake(t, client, Config{}) {
		if action.Kind != Noop {
			t.Fatalf("second pass decided %v", action)
		}
	}
}

func TestPRStates(t *testing.T) {
	tests := []struct {
		name        string
		mutate      func(*gh.PR)
		config      Config
		wantKind    Kind
		wantAttempt int
	}{
		{"conflicts regenerate and use an attempt", func(pr *gh.PR) { pr.Conflicted = true }, Config{}, RegenerateHop, 2},
		{"conflicts at the cap escalate", func(pr *gh.PR) { pr.Conflicted = true }, Config{MaxAttempts: 1}, Escalate, 0},
		{"behind base updates without an attempt", func(pr *gh.PR) { pr.Behind = true }, Config{}, RegenerateHop, 1},
		{"behind base at the cap still updates", func(pr *gh.PR) { pr.Behind = true }, Config{MaxAttempts: 1}, RegenerateHop, 1},
		{"human commit hands off", func(pr *gh.PR) { pr.Conflicted, pr.HumanEdited = true, true }, Config{}, Noop, 0},
		{"needs-human label stops", func(pr *gh.PR) {
			pr.Conflicted = true
			pr.Labels = append(pr.Labels, NeedsHumanLabel)
		}, Config{}, Noop, 0},
		{"merged is done", func(pr *gh.PR) { pr.Merged, pr.State = true, "closed" }, Config{}, Noop, 0},
		{"closed by a human is not reopened", func(pr *gh.PR) { pr.State = "closed" }, Config{}, Noop, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := world(t)
			mergeA(client, 12, "aaa", t0)
			pr := droverPR(7, "aaa", "org/repo-b@master", 1)
			test.mutate(&pr)
			client.PRs = []gh.PR{pr, droverPR(8, "aaa", "org/repo-b@release", 1)}

			action := reconcileFake(t, client, test.config)[0]

			if action.Kind != test.wantKind || action.Attempt != test.wantAttempt {
				t.Fatalf("got %v, want kind %s attempt %d", action, test.wantKind, test.wantAttempt)
			}
		})
	}
}

func TestNextHopStartsOnlyAfterUpstreamMergesAndTriggerFires(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)
	mergedPR := droverPR(9, "aaa", "org/repo-b@release", 1)
	mergedPR.Merged, mergedPR.State = true, "closed"
	client.PRs = []gh.PR{droverPR(8, "aaa", "org/repo-b@master", 1), mergedPR}

	// Before repo-b's own trigger fires, nothing goes to repo-c.
	for _, action := range reconcileFake(t, client, Config{}) {
		if action.Repo == "org/repo-c" {
			t.Fatalf("hop into repo-c before repo-b released: %v", action)
		}
	}

	// repo-b's master merge is no event (only release counts); the release
	// merge is, and it is the merged Drover PR #9.
	client.Merged["org/repo-b@release"] = []gh.MergedPR{
		{Number: 9, MergeSHA: "bbb", MergedAt: t0.Add(time.Hour), Files: []string{"charts/component-a/Chart.yaml"}},
	}
	var hopIntoC *Action
	actions := reconcileFake(t, client, Config{})
	for i := range actions {
		if actions[i].Kind == StartHop && actions[i].Repo == "org/repo-c" {
			hopIntoC = &actions[i]
		}
	}
	if hopIntoC == nil {
		t.Fatalf("no hop into repo-c: %v", actions)
	}
	if !reflect.DeepEqual(hopIntoC.Includes, []string{chainA("aaa")}) {
		t.Fatalf("includes = %v, want the upstream chain", hopIntoC.Includes)
	}
}

func TestQueueRule(t *testing.T) {
	t.Run("two new events: oldest first, newer blocked", func(t *testing.T) {
		client := world(t)
		reachChainA(client, 10, "old", t0.Add(-time.Hour))
		mergeA(client, 12, "aaa", t0)
		mergeA(client, 13, "bbb", t0.Add(time.Hour))

		actions := reconcileFake(t, client, Config{})[2:] // after the finished chain's two noops

		wantSummaries(t, actions,
			"start-hop org/repo-b@master", "start-hop org/repo-b@release",
			"blocked org/repo-b@master", "blocked org/repo-b@release")
		if actions[2].Chain != chainA("bbb") || !strings.Contains(actions[2].Reason, chainA("aaa")) {
			t.Fatalf("bad blocked action %v", actions[2])
		}
	})
	t.Run("parallel mode starts every chain at once", func(t *testing.T) {
		client := world(t)
		key := fake.FileKey("org/repo-b", "master", discover.ReleasePath)
		client.Files[key] = []byte(strings.Replace(string(client.Files[key]),
			"component: component-a\n---", "component: component-a\n        mode: parallel\n---", 1))
		reachChainA(client, 10, "old", t0.Add(-time.Hour))
		mergeA(client, 12, "aaa", t0)
		mergeA(client, 13, "bbb", t0.Add(time.Hour))

		actions := reconcileFake(t, client, Config{})[2:]

		wantSummaries(t, actions,
			"start-hop org/repo-b@master", "start-hop org/repo-b@release",
			"start-hop org/repo-b@master", "start-hop org/repo-b@release")
	})
	t.Run("earlier PR still open blocks the newer event", func(t *testing.T) {
		client := world(t)
		mergeA(client, 12, "aaa", t0)
		mergeA(client, 13, "bbb", t0.Add(time.Hour))
		client.PRs = []gh.PR{droverPR(7, "aaa", "org/repo-b@master", 1), droverPR(8, "aaa", "org/repo-b@release", 1)}

		wantSummaries(t, reconcileFake(t, client, Config{}),
			"noop org/repo-b@master", "noop org/repo-b@release",
			"blocked org/repo-b@master", "blocked org/repo-b@release")
	})
	t.Run("merged earlier PR frees the queue", func(t *testing.T) {
		client := world(t)
		mergeA(client, 12, "aaa", t0)
		mergeA(client, 13, "bbb", t0.Add(time.Hour))
		for index, hop := range []string{"org/repo-b@master", "org/repo-b@release"} {
			pr := droverPR(7+index, "aaa", hop, 1)
			pr.Merged, pr.State = true, "closed"
			client.PRs = append(client.PRs, pr)
		}

		wantSummaries(t, reconcileFake(t, client, Config{}),
			"noop org/repo-b@master", "noop org/repo-b@release",
			"start-hop org/repo-b@master", "start-hop org/repo-b@release")
	})
}

func TestCycleIsNotFollowed(t *testing.T) {
	client := fake.NewClient()
	addRepo := func(name, target, upstream string) {
		repo := "org/" + name
		client.AddRepo(repo, "master", "drover")
		client.Files[fake.FileKey(repo, "master", discover.ReleasePath)] = []byte(`---
drover: v1
components:
  - name: c
    paths: [src/**]
    trigger: merge
    branches: [master]
    targets:
      - repo: org/` + target + `
        branches: [master]
    adopts:
      - upstream: org/` + upstream + `
        component: c
---
`)
	}
	addRepo("repo-x", "repo-y", "repo-y")
	addRepo("repo-y", "repo-x", "repo-x")

	// repo-x released (chain X); its PR into repo-y merged and repo-y released
	// on that merge. The new chain must not go back into repo-x.
	upstreamMarker := marker.Marker{
		V: 1, Chain: marker.ChainID("org/repo-x", "c", "xxx"), Origin: "org/repo-x@xxx",
		Component: "c", Hop: "org/repo-y@master", Attempt: 1,
	}
	client.PRs = []gh.PR{{
		Repo: "org/repo-y", Number: 4, State: "closed", Merged: true,
		Labels: []string{"drover"}, Body: upstreamMarker.Encode(),
	}}
	client.Merged["org/repo-y@master"] = []gh.MergedPR{
		{Number: 4, MergeSHA: "yyy", MergedAt: t0, Files: []string{"src/a"}},
	}

	var fromRepoY *Action
	actions := reconcileFake(t, client, Config{})
	for i := range actions {
		if actions[i].Event != nil && actions[i].Event.Repo == "org/repo-y" {
			fromRepoY = &actions[i]
		}
	}

	if fromRepoY == nil || fromRepoY.Kind != Noop || !strings.Contains(fromRepoY.Reason, "cycle") {
		t.Fatalf("got %v, want a cycle noop", actions)
	}
}

func TestBrokenEdgeIsNeverActedOn(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)
	// repo-b stops adopting repo-a: one-sided edge.
	client.Files[fake.FileKey("org/repo-b", "master", discover.ReleasePath)] = []byte(
		"---\ndrover: v1\ncomponents:\n  - name: other\n---\n")

	actions := reconcileFake(t, client, Config{})

	wantSummaries(t, actions, "noop org/repo-b")
	if !strings.Contains(actions[0].Reason, "broken edge") {
		t.Fatalf("reason = %q", actions[0].Reason)
	}
}

func TestAmbiguousMarkerIsFlaggedNotGuessed(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)
	client.PRs = []gh.PR{{Repo: "org/repo-b", Number: 3, State: "open", Labels: []string{"drover"}, Body: "hand labelled"}}

	actions := reconcileFake(t, client, Config{})

	last := actions[len(actions)-1]
	if last.Kind != FlagAmbiguity || last.PR != 3 || last.Repo != "org/repo-b" {
		t.Fatalf("got %v", actions)
	}
	// The ambiguous PR does not stop the unrelated hops from starting.
	if actions[0].Kind != StartHop {
		t.Fatalf("got %v", actions)
	}
}

func TestCursor(t *testing.T) {
	startedChains := func(actions []Action) []string {
		var chains []string
		for _, action := range actions {
			if action.Kind == StartHop && action.Branch == "master" {
				chains = append(chains, action.Chain)
			}
		}
		return chains
	}

	t.Run("first adoption starts only the newest event", func(t *testing.T) {
		client := world(t)
		mergeA(client, 11, "old", t0)
		mergeA(client, 12, "new", t0.Add(time.Hour))

		got := startedChains(reconcileFake(t, client, Config{}))

		if !reflect.DeepEqual(got, []string{chainA("new")}) {
			t.Fatalf("started %v, want only the newest", got)
		}
	})
	t.Run("events after the cursor start, earlier ones do not", func(t *testing.T) {
		client := world(t)
		mergeA(client, 10, "skipped", t0) // never got a chain, but is before the cursor
		reachChainA(client, 11, "reached", t0.Add(time.Hour))
		mergeA(client, 12, "next", t0.Add(2*time.Hour))
		mergeA(client, 13, "last", t0.Add(3*time.Hour))

		got := startedChains(reconcileFake(t, client, Config{}))

		if !reflect.DeepEqual(got, []string{chainA("next")}) { // "last" is queued behind "next"
			t.Fatalf("started %v, want only the event right after the cursor", got)
		}
	})
	t.Run("a chain closed by a human still counts as reached", func(t *testing.T) {
		client := world(t)
		mergeA(client, 11, "closed", t0)
		for _, hop := range []string{"org/repo-b@master", "org/repo-b@release"} {
			pr := droverPR(7, "closed", hop, 1)
			pr.State = "closed"
			client.PRs = append(client.PRs, pr)
		}

		if got := startedChains(reconcileFake(t, client, Config{})); len(got) != 0 {
			t.Fatalf("reopened a closed chain: %v", got)
		}
	})
	t.Run("a half-started cursor event gets its missing hop", func(t *testing.T) {
		client := world(t)
		mergeA(client, 11, "half", t0)
		client.PRs = []gh.PR{droverPR(7, "half", "org/repo-b@master", 1)}

		wantSummaries(t, reconcileFake(t, client, Config{}), "noop org/repo-b@master", "start-hop org/repo-b@release")
	})
	t.Run("a chain before the cursor is still looked after", func(t *testing.T) {
		client := world(t)
		mergeA(client, 11, "earlier", t0)
		conflicted := droverPR(7, "earlier", "org/repo-b@master", 1)
		conflicted.Conflicted = true
		client.PRs = []gh.PR{conflicted, droverPR(8, "earlier", "org/repo-b@release", 1)}
		reachChainA(client, 12, "later", t0.Add(time.Hour))

		kinds := map[string]Kind{}
		for _, action := range reconcileFake(t, client, Config{}) {
			if action.Chain == chainA("earlier") {
				kinds[action.Branch] = action.Kind
			}
		}

		if kinds["master"] != RegenerateHop {
			t.Fatalf("conflicted PR of an older chain was not healed: %v", kinds)
		}
	})
}

func TestDeterministic(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)
	mergeA(client, 13, "bbb", t0.Add(time.Hour))
	first := reconcileFake(t, client, Config{})

	for run := 0; run < 5; run++ {
		if again := reconcileFake(t, client, Config{}); !reflect.DeepEqual(summaries(again), summaries(first)) {
			t.Fatalf("run %d differs:\n%q\n%q", run, summaries(again), summaries(first))
		}
	}
}

func TestDescendantsFollowMergedDroverPRs(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)
	mergeA(client, 13, "zzz", t0.Add(2*time.Hour)) // an unrelated later change in repo-a
	mergedPR := droverPR(9, "aaa", "org/repo-b@release", 1)
	mergedPR.Merged, mergedPR.State = true, "closed"
	client.PRs = []gh.PR{droverPR(8, "aaa", "org/repo-b@master", 1), mergedPR}
	client.Merged["org/repo-b@release"] = []gh.MergedPR{
		{Number: 9, MergeSHA: "bbb", MergedAt: t0.Add(time.Hour), Files: []string{"charts/component-a/Chart.yaml"}},
	}
	observed, err := discover.Discover(context.Background(), client, discover.Options{})
	if err != nil {
		t.Fatal(err)
	}

	descendants := Descendants(observed, chainA("aaa"))

	if len(descendants) != 1 || descendants[0].Repo != "org/repo-b" || descendants[0].SHA != "bbb" {
		t.Fatalf("descendants = %+v, want only repo-b's merge of PR #9", descendants)
	}
	if got := Descendants(observed, chainA("zzz")); len(got) != 0 {
		t.Errorf("an unrelated change has descendants: %+v", got)
	}
}

// sequenceB makes repo-b adopt component-a with a branch order.
func sequenceB(client *fake.Client) {
	client.Files[fake.FileKey("org/repo-b", "master", ".github/drover/release.md")] = []byte(`---
drover: v1
components:
  - name: component-a
    paths: [charts/component-a/**]
    trigger: merge
    branches: [release]
    targets:
      - repo: org/repo-c
        branches: [master]
    adopts:
      - upstream: org/repo-a
        component: component-a
        sequence: [master, release]
---
`)
}

func TestSequenceHoldsLaterBranchUntilEarlierIsMerged(t *testing.T) {
	client := world(t)
	sequenceB(client)
	mergeA(client, 12, "aaa", t0)

	// Nothing started: only the first branch of the sequence may.
	actions := reconcileFake(t, client, Config{})
	wantSummaries(t, actions, "start-hop org/repo-b@master", "blocked org/repo-b@release")
	if !strings.Contains(actions[1].Reason, "waiting for org/repo-b@master") {
		t.Errorf("reason = %q", actions[1].Reason)
	}

	// The first PR is open, not merged: the second still waits.
	client.PRs = []gh.PR{droverPR(7, "aaa", "org/repo-b@master", 1)}
	wantSummaries(t, reconcileFake(t, client, Config{}), "noop org/repo-b@master", "blocked org/repo-b@release")

	// Closed by a human is not merged either: the second keeps waiting.
	closed := droverPR(7, "aaa", "org/repo-b@master", 1)
	closed.State = "closed"
	client.PRs = []gh.PR{closed}
	wantSummaries(t, reconcileFake(t, client, Config{}), "noop org/repo-b@master", "blocked org/repo-b@release")

	// Merged: the second branch starts.
	merged := droverPR(7, "aaa", "org/repo-b@master", 1)
	merged.Merged, merged.State = true, "closed"
	client.PRs = []gh.PR{merged}
	wantSummaries(t, reconcileFake(t, client, Config{}), "noop org/repo-b@master", "start-hop org/repo-b@release")
}

func TestWithoutSequenceBothBranchesStartTogether(t *testing.T) {
	client := world(t)
	mergeA(client, 12, "aaa", t0)
	wantSummaries(t, reconcileFake(t, client, Config{}), "start-hop org/repo-b@master", "start-hop org/repo-b@release")
}
