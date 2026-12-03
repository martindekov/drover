# Hack week, Day 3: what was done and decided

Handoff notes so a new session can start Day 4 from files alone. Read after
README.md, docs/DESIGN.md, docs/day-1.md and docs/day-2.md. DESIGN.md Section 13
("M4 and validate choices") holds the decisions in short form; this file adds
the reasoning, how to try it and the Day 4 plan.

## Status

* `drover-hop-validate` and `drover-hop` (M4) are done and tested offline:
  `go vet` and `go test` pass for `cmd`, `internal` and `e2e`.
* **Verified on real GitHub** with the three synthetic repos: dry-run, then a real
  run opened PRs #3 (master) and #4 (release) in repo-b with the right diffs,
  label, marker and a Drover-signed commit; a second run reported both as
  healthy. Regenerate, escalate and `ListChecks` are tested offline only.
* Work is on branch `day-3`. The owner commits the **code** (`cmd`, `internal`)
  as one PR, "Add hop validate and gh write capability", and does **not**
  commit the docs that day; check `git status` and `git log` first. The docs
  (this file, DESIGN.md Sections 4, 11, 12, 13, 14, 15) may therefore still be
  uncommitted or on another branch. Next sessions: commit them separately.
* The owner reviewed the code only partly (validate, gh, agent, a lint fix in
  `hop/pr.go`; `hop/adopt.go` and `cmd/drover/reconcile.go` were not walked
  through). Treat those two as unreviewed.

## What exists (new today)

```
internal/validate/  command.go    RunCommand: scrubbed env, process group, timeout,
                                  output cap
                    protected.go  CheckProtectedPaths (doublestar), AlwaysProtected
                    changes.go    ChangedFiles: staged diff, both sides of renames
internal/agent/     agent.go      Runner interface, Task, Result
                    scripted.go   ScriptedRunner: the Section 16 edit, no model
internal/hop/       hop.go        Executor, Outcome, dispatch by action kind
                    adopt.go      the procedure for StartHop / RegenerateHop
                    git.go        git CLI, credentials via GIT_CONFIG_* env
                    pr.go         marker, PR body, commit title
internal/gh/        github_write.go  FindPR, CreatePR, UpdatePRBody, AddLabels,
                                     ListChecks
internal/gh/fake/   write.go      the same on the in-memory client, records calls
cmd/drover/         reconcile.go  now executes; --runner, --dry-run
```

## How to build and try

    go vet ./cmd/... ./internal/... ./e2e/... && go test ./cmd/... ./internal/... ./e2e/...
    go build -o drover ./cmd/drover

(`./...` also works for `go test`; use explicit paths for `gofmt -l`, because
`.local/` holds private checkouts.)

Offline, plan only:

    ./drover reconcile --fixture e2e

Against the three synthetic repos (see docs/day-2.md for the setup):

    export GITHUB_TOKEN=...   # fine-grained PAT: Contents and Pull requests
                              # read and write, Metadata read, only those repos
    ./drover reconcile --owner <user> --dry-run     # diffs, no push
    ./drover reconcile --owner <user>               # pushes and opens PRs
    ./drover reconcile --owner <user> --interval 5m # retry loop for search lag

The synthetic repos need `charts/component-a/` with a `Chart.yaml` containing a
`version:` line in repo-a, and in repo-b on `master` (`0.0.0-dev`) and `release`
(`1.10.0-dev.0`). The runbook in repo-b must not list `helm`/`kubeconform`
gates unless those are installed; use simple gates such as
`test -f charts/component-a/Chart.yaml`.

## Decisions made (and why)

From the discussion at the start of the day:

* **First adoption and the release trigger.** A human decides when work is good
  to release, after merging as many PRs as they like. The trigger is an explicit
  dispatch (`drover release <repo>@<sha> [--base <sha>]`, also as a
  `workflow_dispatch` workflow). Label and comment triggers were considered and
  dropped. Recorded in Section 15 and Section 12. Not built today.
* **Sign-off.** Drover commits as a bot, signed off by Drover, like a merge bot
  does; the approver should be `Co-authored-by` and merges manually. Sign-off is
  built; the co-author is not (who the approver is, is open).
* **Event discovery stays as is** (last 30 merged PRs per branch) for the proof
  of concept. A PR missing from listings for about 20 minutes was seen on Day 2;
  the answer is to retry (`--interval 5m`), not to redesign today.
* **Checks.** `ListChecks` is on `gh.Client`; reconcile does not use it yet.
* **No generated mock.** The fake records `Created` and `Updated`, which is
  enough for call assertions; the planned `moq` was dropped.

From building:

* The hop never lets the agent near a token: `Token` is only given to Drover's
  git commands, as `GIT_CONFIG_*` environment variables (never in arguments or
  the URL). The sandboxed commands run with a scrubbed environment.
* `blocked` on a failing precondition happens before the runner is called and
  uses no attempt. A runner error is an error (infra), not a failed gate.
* The runbook is read from the target checkout at the base tip, not from the
  default branch.
* `FindPR` (a list by head branch) guards against duplicate PRs, because search
  lags. A `StartHop` whose PR exists is skipped.
* Force push of Drover branches is accepted: reconcile does not regenerate a PR
  with a human commit.
* Protected paths always include workflows and `*secret*.yaml`/`.yml`.

## Bugs found while building

* Real GitHub, not the mocks, showed two: the default commit email
  `drover@users.noreply.github.com` made GitHub attribute commits to the real
  account `drover` (now `drover@drover.invalid`, flag `--identity`), and
  human-edit detection compared commit authors with the PR author (the token's
  owner), so every Drover PR looked human-edited and would never be healed (now
  compared with the PR's first commit).

* A writer that returns a short count makes `os/exec` close the pipe, killing
  the command with SIGPIPE (exit 141). The output cap now reports the full
  length and drops the excess.
* `git diff --name-status` without `-z` quotes odd paths; `-z` with a second
  path for renames and copies is parsed instead.

## Known gaps

* No network restriction in the sandbox (bwrap is available; Section 12).
* The hop does not compute the upstream diff since the previous origin
  (Section 6 step 3); the runner only gets the upstream checkout.
* Failing checks are not acted on (`ListChecks` exists, unused).
* `drover reconcile --fixture` prints a plan only.
* `RegenerateHop` and `Escalate` are tested against the fake only.
* Humans' `Co-authored-by` is not added.
* Still true from Day 2: `SearchPRs` result flags (conflicted, behind, human
  edited) are unverified on real GitHub; the first real hop PR can check them.

## Review session notes (answers given, for the next agent)

* `validate/command.go` wraps `os/exec`; no library adds the allowlisted
  environment, process-group kill and output cap together. Real isolation is
  `bwrap` as an external program, later. `LANG` is the locale variable (not the C
  language); it is only passed through so git and helm decode names and messages
  correctly. Dropping it is possible if a smaller environment is wanted.
* `AlwaysProtected` is `.github/workflows/**` plus `**/*secret*.yaml|yml`, from
  DESIGN.md Section 10. The secret patterns are a Drover default for committed
  Kubernetes Secret manifests in the target repo, not a GitHub convention. The
  runbook adds its own list on top.
* `hop.Status` values are typed constants for outcomes shown to the user and
  asserted in tests.
* `agent.Runner` is the plug point: `scripted.go` is the no-model runner and
  test double; a subprocess runner (Claude or another CLI) is the next
  implementation; a GitHub Actions runner would be asynchronous and needs more
  design.
* A gopls warning in `hop/pr.go` (`WriteString(summary + ...)`) was fixed with
  `fmt.Fprintf`.

## Design decisions from the end of Day 3 (all documented, none built)

1. **Trigger is a dispatch**, not a label or comment: `drover release
   <repo>@<sha> [--base <sha>]`, also as a `workflow_dispatch` workflow. The
   human decides the release point after any number of merges. Section 15.
2. **Diff:** code computes `base..sha`; the runner gets the range (what changed)
   and the snapshot at `sha` (ground truth). The runner decides only how to
   apply, never whether or what to release. `base` defaults to the origin sha in
   the marker of the latest Drover PR for the component; required on the first
   release. No cherry-picking one PR out of the middle.
3. **Continuation:** the dispatch starts the chain; merging a Drover PR is the
   consent to continue and later reconcile passes (schedule, PR-merged workflow
   or `--interval`) start the next hops. Eventually consistent, idempotent.
4. **Open:** a blocked request leaves no trace in GitHub (suggested fix: a
   per-chain tracking issue, which also gives `drover cancel` a handle); whether
   source components need `trigger: manual` so scheduled passes do not treat
   merges as events; retry semantics; co-author identity.
5. **M6b trace** (`drover status --trace <chain-or-sha>`, group by chain, hide
   history) and **`drover cancel <chain>`** are planned, Sections 11 and 12.

## Starting Day 4 (for the next agent)

Read README.md, docs/DESIGN.md, docs/day-1.md, day-2.md, this file. Then
`git status` and `git log`. Suggested order: (1) `drover release` with the
injected origin, the range diff plus snapshot and the default base; (2) M6b
trace; (3) `drover cancel` and the tracking-issue decision; (4) the subprocess
agent runner (M5) and a gate that can fail for the self-heal demo; (5) fix the
repo-c contract, verify regenerate and escalate on real GitHub, wire
`ListChecks`. Confirm the order with the owner. Working preferences are in
day-1.md and day-2.md and the memory notes: full readable names, no one-use
aliases, ASCII only, libraries over custom code, separate PRs, no commits
unless asked. The repo-a PR 4 `drover` label should be removed by the owner or
the ambiguity flag persists.

## Day 4 plan

Skills: `drover-agent-runner`, then demo rehearsal.

* Exercise regenerate on real GitHub: merge a repo-b PR or push to its base so
  a Drover PR is behind, run `reconcile`, and check `UpdatePRBody`, force push and
  the behind flag with a slashed branch.
* Subprocess runner behind `internal/agent.Runner`, with the gate-feedback loop
  already in `hop`. Pick the agent CLI invocation with the user.
* Triage with a recorded infra-failure log fixture (needs `ListChecks` wired in).
* Output and trace (M6b, DESIGN.md Section 11): group by chain, hide history,
  `drover status --trace <chain-or-sha>`.
* Dispatch trigger (Section 15, now first): `drover release <repo>@<sha>
  [--base <sha>]` injecting one origin event, the range diff plus snapshot for
  the runner, default base from the latest marker. Then the `workflow_dispatch`
  workflow, and the tracking-issue question for blocked requests.
* `drover cancel <chain>` and a retry decision (Section 12).
* Fix the repo-c synthetic contract (placeholder `helm show chart` precondition
  on an unreachable host keeps its hop `blocked`).
