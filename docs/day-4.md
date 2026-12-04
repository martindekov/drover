# Hack week, Day 4: what was done and decided

Handoff notes. Read after README.md, docs/DESIGN.md and day-1 to day-3.
Decisions are in DESIGN.md Section 13 ("Day 4 choices"). How to play the demo
is in docs/demo.md.

## Status

Built today and **run on the real synthetic repos** (docs/test-plan.md T1 and T2
passed, recorded in DESIGN.md Section 14):

* `drover release <repo>@<ref> [--base] [--component] [--branch]`: injects one
  origin (full sha; base defaults to the origin of the previous release), runs
  reconcile and the hop executor for it. Rerunning the same command after
  merging **continues the chain** to the next repository
  (`reconcile.Descendants`), so only the original commit is ever named.
* `adopts.sequence: [master, release]`: branches of one target repo in order
  (the later one waits until the earlier PR of the chain is merged); default is
  parallel. Real run: only the `master` PR opened, `release` was `blocked`, then
  opened after the merge.
* `--runner claude` (`agent.SubprocessRunner`): headless Claude Code on Bedrock,
  `sonnet`, budget cap per run, environment allowlist (plus the `env` block of
  `~/.claude/settings.json`), **inside bubblewrap** (`--no-sandbox` to disable).
  It did the make-based repo-b procedure, the repo-c script and the repo-d prose
  edit on real PRs.
* Conflict healing: a human push to repo-b `master` made the open Drover PR
  conflict; the next run did `regenerate-hop attempt=2` with a repair prompt, kept
  the `# local:` line, force-pushed, and the PR became mergeable.
* `drover cancel <chain>`: verified on real GitHub for a chain with no PRs (tag
  `drover-cancelled/<chain>`, hidden from `status`, refused by `release`). Closing
  PRs and deleting branches are offline-tested only.
* `drover status` hides finished work: merged and closed hops, and chains with
  nothing left; `--show merged,closed` reveals them. `drover release` folds
  settled hops into one line.
* Demo repositories (pushed): repo-b (Makefile, platform chart with a real helm
  lock file, ordered runbook, `sequence`), repo-c (consumer chart, bump script),
  repo-d (prose-only runbook).

Not run (docs/test-plan.md): T3 renamed key on GitHub, T4 a failing gate for
real, T5 cancel with open PRs, T6 a human-closed hop. T1 and T2 showed the
paths they depend on working, so these were left out on purpose.

## Findings from the real runs

* The sandbox hides `~/.claude/settings.json`, where Bedrock and the model ids
  live, so the agent asked for `/login`: Drover now passes its allowlisted `env`
  block. `aws sso login` belongs to the SSO profile (`my-sso`), not to the assumed
  role profile (`bedrock`).
* A first design made the user name each repository's new sha; chains are now
  followed through the PR markers.
* Hiding finished work is derived from PR state, not stored, so it cannot go
  stale.

## Discussions and decisions (in the order they came up)

Short form of each is in DESIGN.md Section 13 ("Day 4 choices"); the reasoning:

1. **Local first, runner second.** Drover is used by one person at a terminal:
   `drover release <commit>` opens the PRs, they merge, they run it again. A
   scheduled Actions runner (which would need an official integration in each
   project) is packaging and UX of the same commands, lower priority. Consequence:
   no workflow files, no secrets in the projects.
2. **A deliberate release trigger.** `drover release <repo>@<ref>`; the human
   decides which commit is the release. It answers the first-adoption diff question
   (base defaults to the origin of the previous release; `--base` for the first).
3. **Healing before publishing, locally.** The gate loop runs before any push; a
   hop that cannot pass its gates opens no PR (`failed`).
4. **Each repo releases in its own way**, written in its own runbook: repo-a a
   plain values change, repo-b make targets and a real helm lock file, repo-c a
   script, repo-d prose only.
5. **Sandbox the agent.** Question: can the agent be kept from walking up the
   tree? Yes: bubblewrap with an empty home and `/tmp`, the target checkout
   read-write, the source read-only, model credentials read-only. The network stays
   open (the agent needs its model), so an injected prompt could exfiltrate what
   the sandbox lets it see; egress filtering is a follow-up.
6. **Bedrock login.** `aws sso login` belongs to the SSO profile, not the assumed
   role. The sandbox hid `~/.claude/settings.json`, so Drover passes its
   allowlisted `env` block to the agent.
7. **Name only the original commit.** The first version made the user name each
   repository's new sha; it now follows the chain through merged Drover PRs, so
   rerunning the same command moves the release forward.
8. **Cancel as a tag.** `drover cancel <chain>` closes open PRs, deletes Drover
   branches, and tags the origin `drover-cancelled/<chain>`, which also works for a
   chain with no PR yet, so state stays in GitHub.
9. **Hide finished work, do not mark it.** Merged and closed hops are hidden
   (`--show merged,closed` reveals them); nothing extra is stored, so nothing goes
   stale.
10. **Branch order inside a repo.** `adopts.sequence: [master, release]`: the later
    branch waits until the earlier PR of the chain is merged, like a hop between
    repositories. A PR that is open or closed by a human does not count as merged.
    Default stays parallel.
11. **Conflict healing** runs as a repair prompt that keeps lines the target's
    owners marked `# local:`; verified on real GitHub. A conflict between a human
    change on the same line the PR changes would leave an empty diff, so the demo
    conflicts on the neighbouring line.
12. **Forks.** Not supported as such: Drover pushes to the target repository
    itself. Fork-only mode (everything in repos you own, upstream PR by hand)
    works today; real fork mode and the local contracts directory are designed, not
    built. See docs/forks.md, including why PRs exist even in your own forks (state,
    consent, review).

## What exists (new today)

```
cmd/drover/release.go            drover release
internal/discover/release.go     ReleaseRequest, ReleaseEvent, default base
internal/cancel/cancel.go         cancel a chain; cmd/drover/cancel.go
internal/agent/subprocess.go     SubprocessRunner, Prompt, environment allowlist
internal/agent/sandbox.go        bubblewrap wrapper
internal/gh                      Client.GetCommit, Commit (github.go, fake)
docs/demo.md                     the demo, step by step
docs/test-plan.md                real-life test plan and results (T1, T2 passed)
docs/forks.md                    forks today and what fork mode needs
```

## Not built (carried over)

* M5 triage (`ListChecks` unused), M6b trace, retry semantics,
  tracking issue, repo-a `trigger: manual` question.
* Network egress limits for the agent, sandboxing the gates (Section 12).
* Forks (Section 12 and 15, "Fork mode"): not supported; Drover pushes to the
  target itself.
* Still unverified on real GitHub: `ClosePR`, `DeleteBranch`, `AddLabels` of
  the escalate path, `ListChecks` (Section 14).

## After the hack week

1. Finish docs/test-plan.md (T3 to T6) and record the results in Section 14.
2. Wire `ListChecks` and triage (Section 6.1) so `wait-for` is real.
3. Egress filtering for the agent; run gates in the sandbox.
4. M6b trace output and retry semantics; fork mode (Section 15).
5. GitHub App auth instead of a PAT; a scheduled `reconcile` workflow is
   packaging of the same commands.
6. `drover init`, the local contract directory (use Drover on projects that
   have not adopted it), `drover graph`.
