package discover

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/marker"
)

// ReleaseRequest is a deliberate release: a human names the commit of a source
// repository that counts as released (DESIGN.md Section 15, dispatch trigger).
type ReleaseRequest struct {
	Repo string
	// Ref is a sha (short or full), branch or tag of the source repository.
	Ref string
	// Component is the released component. Optional when the repository has
	// exactly one component with targets.
	Component string
	// Branch is the source branch the release is on. Optional, default is the
	// first branch of the component.
	Branch string
	// Base is the ref the change is measured from. Optional: it defaults to the
	// origin of the latest Drover PR of the component.
	Base string
}

// ReleaseEvent turns a request into an Event, resolving refs to full shas so
// the chain ID is the same however the commit was named. It reads the
// component from the source repository's release.md in observed.
func ReleaseEvent(ctx context.Context, client gh.Client, observed *Observed, request ReleaseRequest) (Event, error) {
	state := observed.Repos[request.Repo]
	switch {
	case state == nil:
		return Event{}, fmt.Errorf("%s is not enrolled (no topic, or not under --owner)", request.Repo)
	case state.Release == nil:
		return Event{}, fmt.Errorf("%s has no usable release.md: %s", request.Repo, state.Problem)
	}

	var releasing []string
	for _, component := range state.Release.Components {
		if len(component.Targets) > 0 {
			releasing = append(releasing, component.Name)
		}
	}
	name := request.Component
	switch {
	case name == "" && len(releasing) == 1:
		name = releasing[0]
	case name == "":
		return Event{}, fmt.Errorf("%s releases several components (%s); pick one with --component", request.Repo, strings.Join(releasing, ", "))
	case !slices.Contains(releasing, name):
		return Event{}, fmt.Errorf("%s has no releasing component %q (has: %s)", request.Repo, name, strings.Join(releasing, ", "))
	}
	component := state.Release.Component(name)
	branch := cmp.Or(request.Branch, component.Branches[0])

	commit, err := client.GetCommit(ctx, request.Repo, request.Ref)
	if err != nil {
		return Event{}, err
	}
	chain := marker.ChainID(request.Repo, name, commit.SHA)
	if observed.Cancelled[chain] {
		return Event{}, fmt.Errorf("chain %s was cancelled; delete the tag %s%s in %s to release it again",
			chain, CancelledTagPrefix, chain, request.Repo)
	}
	base, err := releaseBase(ctx, client, observed, request, name, commit.SHA)
	if err != nil {
		return Event{}, err
	}
	return Event{
		Repo: request.Repo, Component: name, Branch: branch, SHA: commit.SHA,
		Title: commit.Title, MergedAt: commit.Date, Base: base,
		ChainID: chain,
	}, nil
}

// releaseBase resolves --base, or finds the origin of the latest Drover PR of
// the component other than this release itself, which is how "the previous release" is remembered without any
// state outside GitHub.
func releaseBase(ctx context.Context, client gh.Client, observed *Observed, request ReleaseRequest, component, origin string) (string, error) {
	if request.Base != "" {
		commit, err := client.GetCommit(ctx, request.Repo, request.Base)
		return commit.SHA, err
	}
	// PR numbers are per repository, so "latest" is the newest origin commit.
	var latest gh.Commit
	checked := map[string]bool{}
	for _, pr := range observed.PRs {
		if pr.Marker == nil || pr.Marker.Component != component {
			continue
		}
		originRepo, originSHA := pr.Marker.OriginRepoSHA()
		if originRepo != request.Repo || checked[originSHA] || originSHA == origin {
			continue
		}
		checked[originSHA] = true
		commit, err := client.GetCommit(ctx, request.Repo, originSHA)
		if err != nil {
			return "", err
		}
		if commit.Date.After(latest.Date) {
			latest = commit
		}
	}
	if latest.SHA == "" {
		return "", fmt.Errorf("no earlier release of %s/%s found: this is the first one, say where to measure from with --base <sha>", request.Repo, component)
	}
	return latest.SHA, nil
}
