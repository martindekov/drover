---
name: drover-github-discovery
description: Implement the GitHub access interface, discovery of enrolled repos/events/in-flight PRs, and `drover status`. Drover milestone M2 (PAT/gh token for hack week, App auth later).
---

# M2 - GitHub interface, discovery, status

## Read first
DESIGN.md Sections 5 and 10, Section 11 M2, Section 13 (deviation entry on PAT).

## Build
* `internal/ghapp` defines a small interface (not the go-github types):
  list enrolled repos (topic `drover`), get file at ref, list merged PRs or
  releases touching paths, search in-flight PRs by label, create/update PR,
  add label, get check status, create/update issue. Keep it minimal; add
  methods only when a caller needs them.
* Implementations: `fake` (in-memory, used by all tests) and `token`
  (google/go-github with a token from `GITHUB_TOKEN`, or `gh auth token`).
  An App-installation implementation (`ghinstallation`) is a later swap behind
  the same interface; do not build it now.
* `internal/discover`: turn the above into an `Observed` struct (repos with
  parsed contracts, candidate events with origin sha, in-flight PRs with
  decoded markers). Conditional requests/ETags are optional for now.
* `drover status`: print chain view from `Observed`; read-only.

## Tests
All against the fake: enrolment by topic, repo without release.md ignored,
event matching by paths and branches, in-flight PR matched to chain by marker,
foreign PR without marker ignored.

## Your steps (needed before the real run, not before the tests)
* Create a GitHub PAT (or use `gh auth login`) with repo scope limited to the
  synthetic repos. Never a token with access to real repositories.
* Create synthetic repos `repo-a`, `repo-b`, `repo-c` under your account and
  add the `drover` topic to each (contents are built in drover-hop).

## Deviation
Hack week uses a PAT/gh token instead of GitHub App auth. Confirm the entry is
in Section 13. The agent still never sees any token.

## End of session
Update Section 11 status ("M2 done, PAT"). Next skill: drover-reconcile.
