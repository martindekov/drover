package hop

import (
	"fmt"
	"strings"

	"github.com/martindekov/drover/internal/marker"
	"github.com/martindekov/drover/internal/reconcile"
)

// DroverLabel marks every Drover PR.
const DroverLabel = "drover"

// markerFor builds the PR marker of an action (DESIGN.md Section 3).
func markerFor(action reconcile.Action) marker.Marker {
	return marker.Marker{
		Chain:     action.Chain,
		Origin:    action.Event.Repo + "@" + action.Event.SHA,
		Ref:       eventRef(action),
		Hop:       action.Repo + "@" + action.Branch,
		Includes:  action.Includes,
		Attempt:   action.Attempt,
		Component: action.Event.Component,
	}
}

// eventRef names the origin for humans: the merged PR, or the short sha of a
// dispatched release.
func eventRef(action reconcile.Action) string {
	if action.Event.PR == 0 {
		return shortSHA(action.Event.SHA)
	}
	return fmt.Sprintf("#%d", action.Event.PR)
}

func shortSHA(sha string) string { return sha[:min(len(sha), 7)] }

func commitTitle(action reconcile.Action) string {
	return fmt.Sprintf("Update %s from %s", action.Event.Component, action.Event.Repo)
}

// prBody is the human summary followed by the marker, so a PR never exists
// without one.
func prBody(action reconcile.Action, summary string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "Drover propagates %s from %s (%s, commit %s) into %s@%s.\n\n",
		action.Event.Component, action.Event.Repo, eventRef(action),
		shortSHA(action.Event.SHA), action.Repo, action.Branch)
	if action.Event.Base != "" {
		fmt.Fprintf(&body, "Changes since %s.\n\n", shortSHA(action.Event.Base))
	}
	if summary != "" {
		fmt.Fprintf(&body, "%s\n\n", summary)
	}
	fmt.Fprintf(&body, "Chain `%s`, attempt %d. Merging this PR does not release %s; its own trigger does.\n\n",
		action.Chain, action.Attempt, action.Repo)
	body.WriteString(markerFor(action).Encode())
	return body.String()
}
