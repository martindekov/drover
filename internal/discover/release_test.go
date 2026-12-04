package discover

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/marker"
)

func TestReleaseEventResolvesShortShaAndDefaultsBase(t *testing.T) {
	client := scenario(t)
	client.Commits["org/repo-a"] = []gh.Commit{
		{SHA: "aaaa1111aaaa1111", Title: "First release", Date: t0.Add(-48 * time.Hour)},
		{SHA: "bbbb2222bbbb2222", Title: "Second release", Date: t0},
	}
	// The first release already opened a PR, which is where its origin is remembered.
	client.PRs = append(client.PRs, gh.PR{Repo: "org/repo-b", Number: 3, State: "open", Labels: []string{"drover"},
		Body: marker.Marker{V: 1, Chain: marker.ChainID("org/repo-a", "component-a", "aaaa1111aaaa1111"),
			Origin: "org/repo-a@aaaa1111aaaa1111", Hop: "org/repo-b@master", Attempt: 1, Component: "component-a"}.Encode()})
	observed, err := Discover(context.Background(), client, Options{SkipEvents: true})
	if err != nil {
		t.Fatal(err)
	}

	event, err := ReleaseEvent(context.Background(), client, observed, ReleaseRequest{Repo: "org/repo-a", Ref: "bbbb"})
	if err != nil {
		t.Fatal(err)
	}
	if event.SHA != "bbbb2222bbbb2222" || event.Base != "aaaa1111aaaa1111" || event.Component != "component-a" {
		t.Errorf("event = %+v", event)
	}
	if want := marker.ChainID("org/repo-a", "component-a", "bbbb2222bbbb2222"); event.ChainID != want {
		t.Errorf("chain = %s, want %s (the full sha, not the short ref)", event.ChainID, want)
	}
	if len(observed.Events) != 0 {
		t.Error("SkipEvents still scanned merged PRs")
	}
}

func TestFirstReleaseNeedsABase(t *testing.T) {
	client := scenario(t)
	client.Commits["org/repo-a"] = []gh.Commit{{SHA: "aaaa1111", Title: "First", Date: t0}}
	observed, err := Discover(context.Background(), client, Options{SkipEvents: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ReleaseEvent(context.Background(), client, observed, ReleaseRequest{Repo: "org/repo-a", Ref: "aaaa"})
	if err == nil || !strings.Contains(err.Error(), "--base") {
		t.Fatalf("err = %v, want a hint to use --base", err)
	}
	client.Commits["org/repo-a"] = append(client.Commits["org/repo-a"], gh.Commit{SHA: "0000base", Date: t0.Add(-time.Hour)})
	event, err := ReleaseEvent(context.Background(), client, observed, ReleaseRequest{Repo: "org/repo-a", Ref: "aaaa", Base: "0000"})
	if err != nil || event.Base != "0000base" {
		t.Fatalf("event = %+v, err = %v", event, err)
	}
}

func TestReleaseEventRejectsUnknowns(t *testing.T) {
	client := scenario(t)
	observed, _ := Discover(context.Background(), client, Options{SkipEvents: true})
	for name, request := range map[string]ReleaseRequest{
		"not enrolled":      {Repo: "org/nope", Ref: "a"},
		"unknown commit":    {Repo: "org/repo-a", Ref: "ffff", Base: "ffff"},
		"unknown component": {Repo: "org/repo-a", Ref: "a", Component: "zzz"},
	} {
		if _, err := ReleaseEvent(context.Background(), client, observed, request); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
