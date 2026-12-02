# Hack week, Day 2: what was done and decided

Handoff notes so a new session can start Day 3 from files alone. Read after
README.md, docs/DESIGN.md and docs/day-1.md. DESIGN.md Section 13 ("M2/M3
choices") holds the decisions in short form; this file adds the reasoning, the
working preferences, how to build and try everything, and the Day 3 plan.

## Status

* M2 (GitHub access, discovery, `drover status`) and M3 (reconcile decisions,
  `drover reconcile` as a plan printer) are done and tested: `go vet ./...` and
  `go test ./...` pass. Everything is on branch `day-2` and **uncommitted**
  (see "Commit plan" at the end).
* Verified against real GitHub with three synthetic private repositories
  (repo-a -> repo-b (master, release) -> repo-c, topic `drover`, contracts on
  `master`): enrolment by topic, `release.md` reading, merged PR events with
  their files, chain ID, `drover status` and `drover reconcile` output. A merge
  in repo-a touching `charts/component-a/**` produced two `start-hop` actions.
  The path through the `gh` CLI login (no `GITHUB_TOKEN`) was verified too.
* Verified over HTTP with a mocked GitHub (`go-github-mock`, 8 tests):
  repository search with paging, file read and not-found, merged PR listing,
  PR search with the conflicted, behind and human-edited flags.
* **Not yet verified on real GitHub:** Drover PR search (no Drover PRs exist
  until M4), conflict detection (`mergeable_state` is computed lazily by
  GitHub), behind-base detection (compare by head SHA; only the compare URL
  shape was checked on a plain branch, not a Drover branch with slashes) and
  human-edit detection.
* The hop-week plan is unchanged: Day 3 = hop-validate + hop, Day 4 = agent
  runner + demo.

## What exists (new today)

```
internal/gh/          gh.go       Client interface (the only door to GitHub)
                      github.go   go-github implementation, generic `pages`
                                  helper for pagination
                      token.go    the only credential lookup (cli/go-gh auth)
internal/gh/fake/     client.go   in-memory Client for tests and `--fixture`
                      fixture.go  scenario loader (mock repos + yaml activity)
internal/discover/    observed.go the snapshot: Observed, RepoState, DroverPR
                      discover.go builds it (repos, contracts, events, PRs),
                                  sorts for determinism
                      events.go   Event and release-event detection (merge
                                  trigger only)
                      hops.go     Hop, its status, expanding an event into the
                                  hops it expects, ChainStarted
internal/reconcile/   action.go   Action and Kind (one decision for one hop)
                      cursor.go   which events may open new work (by position)
                      lineage.go  walk PR markers back: includes and cycles
                      reconcile.go the pure decision loop (passState)
internal/contract/    release.go  gained Adopt.Mode and Edge.Mode
cmd/drover/           client.go   connect(): fixture or real GitHub
                      status.go   `drover status` and its text rendering
                      reconcile.go `drover reconcile` (prints a plan)
e2e/fixture.yaml      default activity for `--fixture e2e`
e2e/scenarios/        fresh-release, queue, parallel, behind-base,
                      conflict-and-escalate, human-edit
```

`drover status` and `drover reconcile` are real commands now. `reconcile`
prints its plan and **executes nothing** until M4 (the output says so).

## How to build, test and try

    go vet ./... && go test ./...
    go build -o drover ./cmd/drover        (binary is git-ignored)

Offline (no GitHub, no token):

    ./drover status --fixture e2e
    ./drover reconcile --fixture e2e --scenario e2e/scenarios/queue.yaml

Against real GitHub (private synthetic repos with topic `drover`):

    export GITHUB_TOKEN=...      # fine-grained PAT; falls back to `gh auth login`
    ./drover status --owner <user>
    ./drover reconcile --owner <user> [--interval 30s]

Setting up the synthetic repos (done once, by hand):

* Create `repo-a`, `repo-b`, `repo-c` (private, with a README), add the topic
  `drover`, make `master` the default branch, give repo-b a `release` branch.
* Copy `e2e/repo-*/.github/drover/` into each, then rewrite `org/repo-` to
  `<owner>/repo-` in the contract files (otherwise every edge is broken).
  Commit with `git commit -s` and push to `master`.
* Merge a PR in repo-a that touches `charts/component-a/` to create an event.
* PAT: fine-grained, only those three repos; Contents, Pull requests and
  Metadata read-only is enough for today. Day 3 needs Contents and Pull
  requests read and write.

## Decisions made (and why)

Short form is in DESIGN.md Section 13. Reasoning:

**GitHub access**
* The package is `internal/gh` (not `ghapp`, since hack week has no App), one
  file per concept. Agent runners will live in `internal/agent`, never here.
* `gh.Token()` is the only place a credential is looked up, through the GitHub
  CLI's own library (`cli/go-gh` `auth.TokenForHost`: `GH_TOKEN` or
  `GITHUB_TOKEN`, then gh's config, then the keyring). It links only a few
  small packages. A missing token is a plain error. `--owner` scopes every
  search so a topic search never wanders across GitHub.
* Libraries over custom code: `google/go-github` v73 (v73 is needed by the mock
  library), `cli/go-gh`, `migueleliasweb/go-github-mock` for testing
  `github.go` over HTTP. `ghinstallation` stays the later App-auth swap.
* The in-memory fake lives in its own package, `internal/gh/fake` (like
  Harvester's `fakeclients`), so `gh` holds only the interface and the real
  client. It stays **hand-written and state-based**: scenarios are data, and
  generated expectation mocks would only move that logic into every test. When
  M4 adds write methods (create PR, label), add a generated mock (`moq` with
  `//go:generate`) for call assertions, next to the fake.
* No custom error sentinels in new code: "not found" is the standard
  `fs.ErrNotExist` wrapped with context; `errors.Is(err, fs.ErrNotExist)` is
  how discovery detects a missing `release.md`. (Day 1's `marker` package still
  has its own `ErrNone`, `ErrMultiple`, `ErrMalformed`, `ErrUnknownVersion`;
  converting them is an open choice.)
* Pagination goes through one generic helper (`pages`), not per-call loops.
  go-github v73 has no iterator helpers.
* Behind-base is found by comparing the PR's head **SHA** with the base branch
  (`CompareCommits`), because Drover branches contain slashes
  (`drover/<chain>/<branch>`) and those do not belong in a compare URL. A mock
  test caught this.

**Discovery**
* The discover package is split by concept: snapshot types, building it, events,
  hops. Rendering is **not** in it: `drover status` prints in
  `cmd/drover/status.go`, since only that command prints and `discover` should
  not know how output looks.
* Sorting stays in `discover` (two short `slices.SortFunc` calls). GitHub cannot
  sort merged PRs by merge time and search results span repositories, while
  reconcile must be deterministic for the same input.
* Discovery reads `release.md` from the default branch only; `runbook.md` is
  read by the hop code. Only the `merge` trigger is discovered; `tag` and
  `release` are reported as notes and skipped.

**Reconcile**
* `Reconcile(observed, config)` is pure and deterministic. Nothing is stored
  between runs: an `Action` is the decision for one hop in this run, never
  state. Position comes from GitHub (PR markers, open/merged state).
* **Cursor (sequence, not time).** For each source stream (repo, component,
  branch) the cursor is the newest event whose chain has started (any PR carries
  its marker). That event and later ones may open hops; earlier ones never do,
  though their existing PRs are still looked after. A chain a human closed still
  counts as reached. With no started chain (first adoption) only the newest
  event may start. This replaced a `--since` window built earlier in the day:
  a window is arbitrary and clock-dependent.
* **Lineage** walks PR markers back (a merged Drover PR is the parent of the
  event it triggers): it provides `includes` (provenance) and cycle protection
  (never open a hop into a repository where an ancestor chain originated, or a
  repo@branch an ancestor already touched). Forward travel comes from the
  `release.md` edges and consent, not from lineage.
* **Attempts count repair only**, because the cap bounds AI spend. A PR with
  conflicts gets `regenerate-hop` with attempt + 1 and escalates at the cap. A
  PR that is merely behind its base gets `regenerate-hop` with the **same**
  attempt (mechanical update) and never escalates. Reruns, infra errors and
  `blocked` also use no attempt. Failing checks/gates will count once detected.
* **`adopts: mode: block | parallel`** (default `block`), chosen by the
  **receiving** repo because it knows whether its bumps collide. Block is the
  queue rule: a hop waits while an earlier open Drover PR from the same source
  component targets the same repo and branch. Parallel skips it and relies on
  healing to repair conflicts.
* `blocked` is decided by reconcile only for the queue rule. A failing
  precondition is found by the hop code when it executes `StartHop`, and it
  reports the hop blocked without consuming an attempt.
* PR state fields are `Behind`, `Conflicted` and `HumanEdited` (any commit by
  someone other than the PR author).

**CLI and fixtures**
* Flags: `--owner` (repeatable) or `--fixture <dir> [--scenario <file>]`;
  `reconcile` also has `--interval` (loop until interrupted, the local mode) and
  `--max-attempts`. `--since` was removed from both commands.
* A scenario file layers GitHub activity (merged PRs, Drover PRs with markers,
  `behind`, `conflicted`, `human-edited`) on the mock repos; a `files:` entry
  overrides a file (how `parallel.yaml` switches repo-b to parallel mode).
* Same binary for local and remote use; local, human-driven use is primary this
  week, and M7 (scheduled Actions workflow) is optional.

## How reconcile finds its place (mental model)

Run N times, it lands in the same place because the input is the same:

1. A human merges in repo-a: that is an **event** (E1), not an action.
2. Run 1: E1's hops into repo-b have no PR, so `start-hop repo-b@master` and
   `@release` (the action names the destination, not repo-a).
3. Runs 2..n: the PRs exist and are open: `noop (PR open and healthy)`.
4. A second repo-a event while those are open: `blocked` (block mode).
5. A human merges the repo-b release PR: that is a new event (E2) in repo-b's
   own stream because its trigger fires. E1's hop becomes `noop (merged)`.
6. E2 has no PR for repo-c: `start-hop repo-c@master` with `includes=[E1]`.
7. Lineage stops any hop back into repo-a or repo-b.

## Goals recorded today (not built)

All in DESIGN.md Sections 12 and 15:

* **`drover init` (alias `drover lasso`):** an agent drafts `release.md` and
  `runbook.md` for a repository. Instructions come from a skill file in
  Drover's own repo, fetched from its raw URL (pinned to a tag or commit, never
  a moving branch, and shown to the user). The agent infers the release process
  from folders like `charts/` or `deployment/` and the commit history; Drover
  validates the output with the contract parser before proposing it.
* **Local contract directory:** use Drover on a project that has not adopted
  it, with contracts in a git-ignored place (for example `.bin/`), for local
  runs only. Changing the path constant is not enough because discovery reads
  from the remote API. Design: a directory (flag or `DROVER_CONTRACT_DIR`,
  laid out `<owner>/<repo>/`) that overrides what GitHub returns, with
  enrolment by the directory's presence. Never read by an instance run.
* **`drover release <repo>@<ref>`:** non-emergency oneshot; inject one origin
  as an event. Reconcile takes events as data, so no redesign is expected.
* **`drover graph`:** static topology and broken edges from the `release.md`
  files; offline-capable.
* **Path-filtered event discovery** (planned for Day 3, see below).

## Working preferences (from this session)

Saved as memory (`feedback-readable-naming`), repeated here:

* No single-letter or abbreviated names (`event`, `hop`, `pr`, `observed`,
  `config`); receivers too. Range by value and name it
  (`for _, event := range observed.Events`), not by index.
* No one-use local aliases: write `hop.PR.Number`, not `pr := hop.PR`.
* Concise but readable: `switch` over if-chains, `slices.Contains` and
  `slices.ContainsFunc` over hand loops, small structs over long parameter
  lists. `+` for two or three string parts, `Sprintf` when there are numbers.
* Type-specific code stays with its type; code that belongs to one command
  (like status rendering) stays with that command.
* Prefer libraries over custom code and say what a library would or would not
  replace before adding or declining it. Never use blunt regex renames on
  common words (it rewrites strings and `%s` verbs); rewrite the file.
* Keep earlier rules: ASCII only, generic names, no commits unless asked,
  separate PRs for separable work, answers to questions are answers, not edits.

## Gotchas found

* Copying a mock contract into a real repository keeps `org/...` names, which
  makes every edge broken. Rewrite to `<owner>/<repo>`.
* `cp -r src/ dest/.` copies the directory into the destination (GNU cp); the
  contract files ended up one level too deep.
* GitHub creates `main`; the mocks use `master` and `release`. The synthetic
  repos were switched to `master` as default and repo-b got a `release` branch.
* GitHub search is eventually consistent: a PR opened seconds ago may not show
  in `SearchPRs`, and the next reconcile would then try to open a duplicate.
  M4 must also check for the branch `drover/<chain>/<branch>` before creating
  a PR (`marker.ParseBranchName` supports this).
* `mergeable_state` is computed lazily; the first read can be empty, so
  `Conflicted` can be a false negative until a later run.
* `ListMergedPRs` sorts by last update, not merge time, so with a limit it can
  skip a merged PR that was never touched again (fixed by the Day 3 discovery
  change below).
* Moving a `--since`-style time window into tests made them clock-dependent;
  the cursor removed that.

## Day 3 plan

Skills, in order: `drover-hop-validate` (sandboxed command execution,
protected-path check), then `drover-hop` (clone, branch, preconditions,
scripted runner, gates, push, open PR with marker and labels, `--dry-run`).

Things to settle or watch:

* **Token and sandbox.** The PAT needs Contents and Pull requests read and
  write for the push. The agent and the sandboxed commands must get a scrubbed
  environment (no `GITHUB_TOKEN`, no `~/.config/gh`). Pushing is `git` over
  HTTPS with the token, done by Drover, not the agent.
* **`gh.Client` write methods:** create PR, add label, update body. Add a
  generated mock (`moq`) for asserting these calls, next to the hand-written
  fake.
* **Duplicate-PR safety:** before creating a PR, also look for the branch
  `drover/<chain>/<branch>`, since search lags (see Gotchas).
* **Executing `StartHop`:** a failing precondition yields "blocked" with no
  attempt consumed, reported back to the plan output.
* **Executing `RegenerateHop`:** an attempt equal to the PR's current attempt
  is a mechanical update (no agent unless the runbook says otherwise); a higher
  attempt is repair work.
* **Replace source event discovery** (last 30 merged PRs plus a files call
  each) with path-filtered commit listing that stops at the cursor: list
  commits with `GET /commits?sha=<branch>&path=<path>`, resolve each to its PR
  with `GET /commits/{sha}/pulls` (this gives the merge commit used for the
  chain ID), dedupe by PR, and stop at the first event whose chain has started.
  Spiked on real repos: the path filter returns the PR's own commit, not the
  merge commit. Only merge commits were tested; check squash and rebase merges
  first. It changes `gh.Client`, discovery and the fake, not reconcile.
* **After the first real hop PR exists,** verify on real GitHub: `SearchPRs`,
  the marker round trip, conflict, behind-base (with a slashed Drover branch)
  and human-edit detection. A by-hand Drover PR (label `drover`, marker in the
  body, branch `drover/<chain>/master`) can exercise these earlier if wanted.
* Section 16 steps 1-3 must yield correct PRs on repo-b master and release. The
  mocks are directory-only; hop tests need real git fixtures.
* Hop code needs `runbook.md` (discovery does not read it): `max-attempts`,
  `preconditions`, `gates`, `protected-paths`.

## Open items and loose ends

* Day 1 loose ends still apply (cross-repo consent check mode, stale skill
  wording for contract and marker, no linter in CI).
* Day 1 code (`contract`, `marker`) predates today's naming style (`c`, `a`,
  `m` variables) and `marker` has its own error sentinels; a style pass was
  offered, not done.
* `status` shows every event, including history before the cursor; marking
  those as history was offered, not done.
* Cycle protection is coarse (any hop into a repo where an ancestor
  originated, regardless of branch).
* `--dry-run` is a global flag that does nothing yet (reconcile never executes).
* `ListRepos`, `SearchPRs` and PR inspection do one extra API call per PR and
  use no ETags; fine for three repos, not for scale.
* Failing checks on a Drover PR are not detected (needs a check-status method).
* Tag and release triggers are not discovered.
* Section 12 items still open: first-adoption diff, DCO identity, branch mapping
  (settled for now as "no mapping"), supersession, local contract directory.
* Naming collision with another project called `drover` is unresolved.

## Commit plan

Nothing is committed. Planned as two PRs, as on Day 1:

1. The code: `internal/gh`, `internal/discover`, `internal/reconcile`, the
   commands, `go.mod`/`go.sum`, the contract `mode` field, DESIGN.md, README and
   this file.
2. The e2e fixtures and scenarios (`e2e/fixture.yaml`, `e2e/scenarios/`, the
   e2e tests and README). The e2e bullet moves to this commit.

Commit message style (imperative upper-case summary, short concept bullets,
`git commit -s`), for example:

    Add GitHub discovery and reconcile decisions

    * Add the gh package: the one door to GitHub behind a small interface,
      with a go-github implementation, a single token lookup and an
      in-memory fake so the rest tests offline
    * Add the discover package: builds a snapshot of the world and expands
      an event into the hops it expects
    * Add the reconcile package: a pure function from that snapshot to a
      list of actions; a cursor picks which events may open new work by
      position, PR markers give lineage, only repair work uses an attempt
    * Add `mode: block | parallel` to `adopts`
    * Make `drover status` and `drover reconcile` real
