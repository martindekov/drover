// Package discover turns what GitHub says into an Observed snapshot: enrolled
// repositories with parsed contracts, events that count as a release, and
// in-flight Drover PRs with decoded markers. It makes no decisions; reconcile
// does that from the snapshot (DESIGN.md Sections 5 and 11 M2).
//
//	observed.go  the snapshot and its parts
//	discover.go  building the snapshot through a gh.Client
//	events.go    release events found in source repositories
//	hops.go      expanding an event into the hops it expects
package discover

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"

	"github.com/martindekov/drover/internal/contract"
	"github.com/martindekov/drover/internal/gh"
)

// ReleasePath is where a repository keeps its release contract.
const ReleasePath = ".github/drover/release.md"

// Options tunes discovery.
type Options struct {
	// Topic marks an enrolled repository. Default "drover".
	Topic string
	// Label marks a Drover PR. Default "drover".
	Label string
	// EventLimit caps merged PRs inspected per repository and branch.
	// Default 30.
	EventLimit int
	// SkipEvents leaves out the scan for merge events, for a dispatched
	// release that names its own origin (see ReleaseRequest).
	SkipEvents bool
}

func (options Options) withDefaults() Options {
	options.Topic = cmp.Or(options.Topic, "drover")
	options.Label = cmp.Or(options.Label, "drover")
	options.EventLimit = cmp.Or(options.EventLimit, 30)
	return options
}

// Discover builds an Observed snapshot through the client. Everything is sorted
// so the same GitHub state always yields the same snapshot: reconcile must be
// deterministic, and GitHub cannot order merged PRs by merge time or search
// results across repositories.
func Discover(ctx context.Context, client gh.Client, options Options) (*Observed, error) {
	options = options.withDefaults()
	observed := &Observed{Repos: map[string]*RepoState{}}

	repos, err := client.ListRepos(ctx, options.Topic)
	if err != nil {
		return nil, fmt.Errorf("list enrolled repositories: %w", err)
	}
	for _, repo := range repos {
		state, err := readRepo(ctx, client, repo)
		if err != nil {
			return nil, err
		}
		observed.Repos[repo.Name] = state
	}

	for _, name := range observed.RepoNames() {
		if state := observed.Repos[name]; state.Release != nil && !options.SkipEvents {
			events, notes, err := findEvents(ctx, client, state, options.EventLimit)
			if err != nil {
				return nil, err
			}
			observed.Events = append(observed.Events, events...)
			observed.Notes = append(observed.Notes, notes...)
		}
	}
	if err := readCancelled(ctx, client, observed); err != nil {
		return nil, err
	}
	observed.Events = slices.DeleteFunc(observed.Events, func(event Event) bool { return observed.Cancelled[event.ChainID] })
	slices.SortFunc(observed.Events, func(first, second Event) int {
		return cmp.Or(first.MergedAt.Compare(second.MergedAt),
			cmp.Compare(first.Repo+first.Component, second.Repo+second.Component))
	})

	prs, err := client.SearchPRs(ctx, options.Label)
	if err != nil {
		return nil, fmt.Errorf("search Drover PRs: %w", err)
	}
	for _, pr := range prs {
		observed.PRs = append(observed.PRs, newDroverPR(pr))
	}
	slices.SortFunc(observed.PRs, func(first, second DroverPR) int {
		return cmp.Or(cmp.Compare(first.Repo, second.Repo), cmp.Compare(first.Number, second.Number))
	})
	return observed, nil
}

// readRepo reads release.md from the default branch. A missing or broken file
// is recorded on the RepoState, not returned as an error: one bad repository
// must not stop the pass.
func readRepo(ctx context.Context, client gh.Client, repo gh.Repo) (*RepoState, error) {
	state := &RepoState{Repo: repo}
	content, err := client.GetFile(ctx, repo.Name, repo.DefaultBranch, ReleasePath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		state.Problem = "no " + ReleasePath
		return state, nil
	case err != nil:
		return nil, fmt.Errorf("read %s of %s: %w", ReleasePath, repo.Name, err)
	}
	if state.Release, err = contract.ParseRelease(bytes.NewReader(content)); err != nil {
		state.Problem = err.Error()
	}
	return state, nil
}
