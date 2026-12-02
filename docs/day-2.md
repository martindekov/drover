# Hack week, Day 2: what was done and decided

Handoff notes so a new session can start Day 3 from files alone. Read after
README.md, docs/DESIGN.md and docs/day-1.md. DESIGN.md Section 13 ("M2/M3
choices") holds the decisions; this file adds the reasoning, how to try it and
the Day 3 plan.

## Status

* M2 (GitHub access, discovery, `drover status`) and M3 (reconcile decisions,
  `drover reconcile` as a plan printer) are done and tested. Everything is on
  branch `day-2` and not yet committed unless the log says otherwise.
* Verified against real GitHub with three synthetic private repositories
  (repo-a -> repo-b (master, release) -> repo-c): enrolment by topic,
  `release.md` reading, merged PR events with files, chain ID. A merge in repo-a
  touching `charts/component-a/**` produced two `start-hop` actions.
* Not yet exercised on real GitHub: Drover PR search, conflict, behind-base and
  human-edit detection (no Drover PRs exist until M4). Behind-base compares
  commits (`CompareCommits`), which is also unverified.

## What exists (new today)

```
internal/gh/          gh.go (Client interface), github.go (go-github, paging
                      helper), token.go (the only credential lookup, via go-gh)
internal/gh/fake/     client.go (in-memory Client), fixture.go (scenario loader)
internal/discover/    observed.go (snapshot types), discover.go (build it),
                      events.go (release events), hops.go (hops and their
                      status). Status rendering lives in the command
                      (cmd/drover/status.go), not in this package
internal/reconcile/   action.go, reconcile.go, lineage.go
cmd/drover/           client.go (connect), status.go, reconcile.go
e2e/fixture.yaml      default activity for `--fixture e2e`
e2e/scenarios/        fresh-release, queue, parallel, behind-base,
                      conflict-and-escalate, human-edit
```

Try it offline:

    go build -o drover ./cmd/drover
    ./drover status --fixture e2e
    ./drover reconcile --fixture e2e --scenario e2e/scenarios/queue.yaml

Try it for real (private synthetic repos tagged with topic `drover`):

    export GITHUB_TOKEN=...            # fine-grained PAT, read-only is enough now
    ./drover status --owner <your-user>
    ./drover reconcile --owner <your-user> [--interval 10m]

## Decisions made (and why)

See DESIGN.md Section 13, "M2/M3 choices". In short:

* Package `internal/gh`, one file per concept; agent runners go in
  `internal/agent`, not here.
* One token source (`gh.Token`: `GITHUB_TOKEN`, then `gh auth token`);
  `--owner` scopes every search.
* Same binary for local and remote use; local, human-driven is primary this
  week, and `reconcile --interval` is the local loop. M7 is optional.
* Reconcile is pure and decides `blocked` only by the queue rule; precondition
  failures are found by hop code at execution time.
* Events start chains by **sequence**, not time: the cursor (newest event
  whose chain started) and later events may open hops; on a first run only the
  newest event does. This replaced a `--since` window built earlier today.
* **Attempts count repair only** (conflicts, later failed gates/checks), since
  the cap bounds AI spend. A PR merely behind its base is updated with the same
  attempt and never escalates.
* `adopts: mode: block | parallel` (default block), set by the receiving repo.
  Parallel skips the queue rule and leans on healing for conflicts.
* `drover reconcile` prints the plan and executes nothing until M4.
* `drover release <repo>@<ref>` (oneshot) and `drover graph` (static topology)
  are wanted later and logged in Section 12; nothing built today blocks them.

## Gotchas found

* Copying a mock contract into a real repository keeps `org/...` names, which
  makes every edge broken. Rewrite to `<owner>/<repo>`.
* `cp -r src/ dest/.` copies the directory into the destination (GNU cp); the
  contract files ended up one level too deep.
* GitHub creates `main`; the mocks use `master` and `release`. The synthetic
  repos were switched to `master` as default and repo-b got a `release` branch.
* Discovery reads `release.md` from the default branch only.

## Day 3 plan

Skills, in order: `drover-hop-validate` (sandboxed command execution,
protected-path check), then `drover-hop` (clone, branch, preconditions, scripted
runner, gates, push, open PR with marker and labels, `--dry-run`).

Things to settle or watch:

* The token needs Contents and Pull requests set to Read and write for the
  push. Regenerate or edit the PAT then. The agent and the sandboxed commands
  must get a scrubbed environment (no `GITHUB_TOKEN`, no `~/.config/gh`).
* `gh.Client` needs write methods (create PR, labels, update body) and a way to
  push: pushing is `git` over HTTPS with the token, done by Drover, not the
  agent.
* Executing `StartHop`: a failing precondition must produce "blocked" with no
  attempt consumed, reported back to the plan output.
* After the first real hop PR exists, verify `SearchPRs`, marker round trip,
  conflict, behind-base and human-edit detection against GitHub.
* Replace source event discovery (last 30 merged PRs plus a files call each)
  with path-filtered commit listing that stops at the cursor; details and the
  caveats to test (squash and rebase merges) are in DESIGN.md Section 12. It
  changes `gh.Client`, discovery and the fakes, not reconcile.
* The hop code must treat a `RegenerateHop` whose attempt equals the PR's
  current attempt as a mechanical update (no agent needed unless the runbook
  says otherwise) and one with a higher attempt as repair work.
* Section 16 steps 1-3 must yield correct PRs on repo-b master and release.
  The mocks are directory-only; hop tests need real git fixtures.

## Open items and loose ends

* Day 1 loose ends still apply (cross-repo consent check mode, stale skill
  wording, no linter in CI).
* `drover graph` and `drover release` ideas, tag/release triggers, failing-
  check drift: see DESIGN.md Section 12.
* Naming collision with another project called `drover` is unresolved.
