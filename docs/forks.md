# Forks: how Drover works with them today, and what it would take

Written at the end of hack week (Day 4) from the discussion that day. Read
after docs/DESIGN.md. Section 12 and 15 of DESIGN.md hold the short form of the
open items; this file has the reasoning, the commands and the options.

## Short answer

* Drover does **not** have a fork mode. It pushes `drover/<chain>/<branch>` to
  the target repository itself and opens a PR from that branch, so it needs
  write access to every repository it works on.
* It **does** work today if every repository in the chain is a repo you own, for
  example your own forks of upstream projects. Drover opens PRs inside your
  forks, you merge them, and the last step, a PR from your fork to upstream, is
  done by hand. This is "fork-only mode".
* A real fork mode (Drover itself pushes to your fork and opens the PR against
  upstream) is a few days of work. It is designed in DESIGN.md Section 15
  ("Fork mode") and summarised at the end of this file. It was not built.

## Why there are PRs at all (and why that feels odd locally)

The question came up: if everything is in my own forks, why does Drover open PRs
against them, only to trace the merging?

A Drover PR is three things at once:

1. **The state.** Drover is stateless by decision (DESIGN.md Section 13): there is
   no database or file. The PR marker (an HTML comment in the body: chain id,
   origin, hop, attempt) is how the next run knows where a chain is. Labels, the
   head branch name and "merged or not" are the rest of the memory.
2. **The consent.** Merging a Drover PR is the human saying "continue". The next
   `drover release` run sees the merge and starts the next hop. Without the PR
   there is nothing to merge and nothing to continue from.
3. **The review.** The agent edited files; the PR is where you look at the diff.

When Drover runs as a scheduled job all of this is invisible. As a local CLI,
where you are the scheduler, the PR is a visible step you may not need for your
own forks. Options that were considered and are **not built**:

* Push only a branch and print the diff; remember the chain with tags or git
  notes instead of PR markers. Less ceremony, but a new place for state, and no
  review UI.
* A `--no-pr` style mode that applies the change locally and leaves committing
  to you. Easy, but it gives up chain following (nothing to find the next hop
  from).
* Keep PRs, accept the step. This is what exists. Merging in a fork costs a
  click and gives the history, the hiding of finished chains and cancel for
  free.

Decision: keep PRs for now. Revisit if the click proves to be the main pain.

## Fork-only mode: how to use it today

The idea: your forks (`you/repo-a`, `you/repo-b`, ...) are the repositories
Drover knows. It never touches the upstream organisation. You open the final PRs
to upstream yourself.

Setup, once per fork:

1. Fork the upstream repositories you want in the chain and clone them.
2. Add the topic `drover` to each fork (topics are not copied by a fork):
   `gh repo edit you/repo-b --add-topic drover`.
3. Commit `.github/drover/release.md` and `runbook.md` to each fork's **default
   branch** (discovery reads `release.md` there; the runbook is read from the
   branch Drover changes, so it must exist on every target branch too). Use the
   fork names everywhere (`you/repo-b`), otherwise every edge is "broken" (the
   consent rule needs both sides to name each other).
4. A token for the forks only: a fine-grained PAT with Contents and Pull
   requests read and write, Metadata read, restricted to those repositories, or
   the `gh` login.
5. Use your own identity so the commits pass DCO checks upstream:
   `--identity "Your Name <you@example.org>"` (default is the bot identity
   `Drover <drover@drover.invalid>`, which a DCO check will not accept).

Daily use, exactly like the demo (docs/demo.md and docs/test-plan.md):

```sh
export OWNER=you
./drover --owner $OWNER release $OWNER/repo-a@<sha> --runner claude --identity "Your Name <you@example.org>"
# merge the PRs Drover opened in your forks, then the SAME command again, until
# it says "Nothing left to do"
```

Merge ordering inside a fork (master first, then release) is `adopts.sequence`
in the fork's `release.md` (DESIGN.md Section 4.1).

The last hop, from your fork to upstream, is by hand. The branch Drover merged
into the fork also contains the contract files and Drover's merge commits, so do
not open the upstream PR from the fork's branch. Build a clean branch instead:

```sh
git fetch upstream
git checkout -b my-change upstream/master
git cherry-pick -x <the single commit of the Drover PR>     # shown in the merged PR
git push origin my-change                                   # then open the PR to upstream
```

The Drover commit is already signed off with your identity.

### What works in fork-only mode

* Everything of the chain: `drover release` following the chain, branch ordering,
  conflict healing, `cancel`, hidden finished work, the Claude runner and the
  sandbox.
* Behind-base handling: when you update a fork's branch from upstream, an open
  Drover PR that fell behind is regenerated on the new tip without using an attempt.
* Upstream's CI does not run in your forks, so `wait-for` entries about it are
  irrelevant there; gates (`make validate` and so on) are what protects a hop.

### The catch

The contract files live in the forks, so every PR to upstream needs the
cherry-pick clean-up above. The fix is the **local contracts directory**
(DESIGN.md Section 12): contracts kept outside the repositories, never
committed, used for local runs only. About a day of work; it also removes the
need for the topic. It is the first thing to build if this mode is used for
real.

## What does not work (real fork mode)

Pushing to a fork while the PR goes to upstream needs changes in several places:

* **Push and PR head:** push the branch to a fork (create it through the API if
  missing), open the PR with head `forkowner:branch` against the upstream base;
  `FindPR` and `DeleteBranch` have to use the fork owner. About 1 day.
* **Finding its own PRs:** Drover needs triage rights on a repository to add the
  `drover` label, and it does not have them upstream. Make labelling best
  effort, fall back to a comment for needs-human, and find PRs by author, the
  `drover/` head prefix and the marker instead. Search is scoped to `--owner`,
  which would have to include the upstream organisation. About 0.5 to 1 day, the
  part most likely to surprise us.
* **Enrolment:** upstream owners did not add the topic or contract files, so
  contracts come from the local directory above. About 1 day.
* **Cancel:** the cancel tag is created in the source repository, which one
  cannot write to; it would go in the fork, or cancel would only close PRs.
* **Token:** a fine-grained PAT cannot open PRs into an organisation's
  repository it does not own the resource for; a classic PAT with `public_repo`
  can.

Total: roughly 2 to 3 days with tests. Risks outside Drover's control: CI on
fork PRs often needs approval, upstream bots and DCO may reject the bot identity
(use `--identity`), branch protection applies. Testing the "no triage rights"
path for real needs a second GitHub account; with an organisation where you are
admin the label succeeds and hides exactly that failure, so that path would be
covered offline with the fake client.

## Decisions

* Fork-only mode is the supported way to use Drover on forked projects now; no
  code change was needed. (Decided Day 4.)
* The local contracts directory is the first thing to build for fork use, before
  real fork mode. (Proposed.)
* Real fork mode is designed (DESIGN.md Section 15) and not built.
* Keep PRs as the state, consent and review mechanism (see above). (Decided.)
* Real repositories' contracts and content stay out of this repository
  (CLAUDE.md); they belong in the forks or, later, in the local contracts
  directory.

## Open questions

* Does an upstream's DCO check accept commits authored and signed off by you but
  pushed by a token? (Expected yes.)
* Which upstream bots (merge bots, backport bots) act on PRs from forks, and
  do they interfere with a Drover-made branch name? Check per upstream.
* Whether an unattended runner is wanted for forks at all; the discussion
  concluded that local use is primary and packaging is secondary.
