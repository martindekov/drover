# Drover Design Notes (Phase 1)

This document turns the README's architecture into concrete decisions so
implementation can proceed one milestone at a time. The README describes
*what* and *why*; this describes *how*. Decisions marked **PROPOSED** are
recommendations that have not been validated by running code; change them
freely, but update this file when you do.

## 1. Scope of Phase 1

A Go CLI, `drover`, with:

* `drover reconcile` - one idempotent pass over all enrolled repositories
  (`--interval` repeats it, which is how it runs locally).
* `drover status` - print the chain view (read-only).

Both can run offline against mock repositories (`--fixture`, Section 13).

Out of scope for Phase 1: `drover release --emergency`, auto-merge, `drover
init`, webhooks, local models. The agent runner interface exists but only one
implementation is built.

## 2. Contract format (PROPOSED)

**Two planes.** The design is organized as two planes, one file each:

* The **release plane** (`release.md`) is the pipeline graph: which nodes
  (components) exist, what connects to what, and what triggers each edge (a
  code change, a tag, a release). It is where merge-train behaviour lives. The
  graph is declared in a decentralized way, one node at a time, and is
  rendered and validated as a whole (cycles, one-sided edges, unreachable
  nodes; planned `drover graph`).
* The **runbook plane** (`runbook.md`) is what happens at a node: the
  procedure, how it uses other tools (for example a backport bot), and how it
  self-heals. The human is the reviewer of the result, not the person running
  `make` and `git commit`.

The rule of thumb: the release plane says *what connects and when*; the
runbook plane says *how a node does its work and recovers*. For example, a
backport from `master` to a release branch is an edge (release plane); posting
the bot command and fixing a conflicting backport is the mechanism (runbook
plane).

**Principle: prose first.** The hard, repo-specific parts (what to copy, in
which order to run commands, how versions are bumped, what differs per branch,
how to fix a failure) are written in the runbook as prose, and the agent
interprets them. They are deliberately *not* encoded as manifest fields:
every rule and outcome cannot be enumerated, and the agent can read the repo
and decide. Frontmatter exists only for two things:

1. what Drover's code must decide cheaply and reliably on every reconcile run
   without calling a model (is this merge an event? which branches get PRs?
   is the hop ready?), and
2. guardrails that must hold even when the model is wrong.

A field that fails both tests belongs in the prose.

Two files per repository, both Markdown with YAML frontmatter. Code reads the
frontmatter and never interprets the body; the agent reads the body.

* `release.md` is **orchestration**: when a component counts as released, who
  consumes it, what it adopts. Read by code on every reconcile run
  (discovery), so it stays small and cheap to parse.
* `runbook.md` is the **procedure and healing contract**: how to do the work,
  what success means, how to repair failures. Read only when a hop runs.

`.github/drover/release.md` (shown for an aggregator repo that holds several
components; a repo with a single component has a single entry):

```markdown
---
drover: v1
components:
  - name: component-a
    paths: [charts/component-a/**]   # a merge touching these is an event
    trigger: merge                   # merge | tag | release (Section 4)
    branches: [release]              # source branches whose events count
    targets:                         # who consumes this component
      - repo: org/repo-c
        branches: [master]           # branches that receive PRs
    adopts:                          # what this component takes from upstream
      - upstream: org/repo-a
        component: component-a
        mode: block                  # block (default) | parallel (Section 4.1)
        sequence: [master, release]  # optional: branch order (Section 4.1)
---
# Release plan: repo-b

Free-form notes for humans and the agent.
```

`.github/drover/runbook.md`:

```markdown
---
drover: v1
preconditions:                # optional, cheap "is it ready" checks
  - helm show chart component-a --repo https://charts.example.org --version "$(yq .version "$DROVER_UPSTREAM_PATH/charts/component-a/Chart.yaml")"
gates:                        # fast checks Drover runs; must exit 0
  - helm dependency update .
  - helm template . | kubeconform -strict
wait-for:                     # the repo's own slow CI checks that must go green
  - image-build
  - integration
protected-paths:
  - .github/workflows/**
max-attempts: 3
---
# Runbook: repo-b

Everything else, in plain language for the agent. For example: copy the
chart directory from the upstream checkout into charts/component-a/; on the
master branch leave the chart version as the placeholder, on the release
branch also increment the prerelease counter in Chart.yaml; run `make
generate` and then `make package` in that order; bump the image tags the chart
references; sign off commits; and what to try when kubeconform reports a
renamed key or a conflict appears. On a pipeline failure the agent may change
release code and resolve conflicts within these rules.
```

Context given to the agent and to precondition/gate commands as environment
variables (no template engine): `DROVER_COMPONENT`, `DROVER_UPSTREAM_REPO`,
`DROVER_UPSTREAM_SHA`, `DROVER_UPSTREAM_PATH` (source checkout at the origin
sha), `DROVER_TARGET_BRANCH`. A precondition or gate script derives anything
else (for example a version) from the checkout itself.

Deliberately **not** in the contracts, and handled in prose: versioning
schemes and version bumping, which file a version is read from, per-branch
differences, ordered build/generate commands, image bumps, commit and PR
conventions, and repair strategies. If experience shows a specific item needs
deterministic enforcement, it can be promoted to a field later (Section 15).

Rules:

* **Consent.** An edge `repo-a -> repo-b` exists only if `repo-a`'s `targets`
  lists `repo-b` **and** `repo-b`'s `adopts` lists `repo-a`. A repository
  cannot push changes into another that has not agreed to adopt them. A
  one-sided declaration is reported as a broken edge.
* The runbook frontmatter has three kinds of check, which run in different
  places:
  * `preconditions` mean *not ready yet*, for example "the upstream chart is
    already published" or "the image tag this PR references exists". They are
    cheap deterministic polls, so waiting costs no model call. A failing
    precondition puts the hop in `blocked`: no agent call, no attempt
    consumed, retried on the next reconcile run. Without this, waiting on an
    external publish step would be mistaken for a broken change.
  * `gates` are fast deterministic checks run by Drover after the agent's
    edit; all must exit 0 before a PR is opened. A failing gate means *broken*
    and enters the repair loop.
  * `wait-for` names slow or asynchronous stages that are the repository's own
    CI on the Drover PR (image build, integration, deploy-and-verify). Drover
    does not run them; it observes the check results across reconcile runs.
    If omitted, the branch's required checks apply. Failures go through
    triage (Section 6.1).
* The agent follows the prose procedure, edits files and may run commands
  inside the sandbox (Section 10) while doing so, including ordered build
  steps. It never decides whether a gate passed; Drover re-runs the gates.
* Deploy-and-verify stages (apply a chart to a cluster and curl the service)
  are the repository's own CI check, listed in `wait-for`. Drover holds no
  cluster credentials. Running such a stage for repositories without one is
  out of scope until an ephemeral-environment design exists.
* `protected-paths` is enforced by Drover by inspecting the diff; a diff that
  touches a protected path is rejected regardless of what the agent says.
* Unknown `drover:` version or malformed frontmatter makes that repository's
  edges *broken edges*: reported in the tracking issue, never guessed.
* Onboarding is itself an agent task: the agent reads a repository and drafts
  its `release.md` and `runbook.md` for the owners to review (see
  `drover init`, Section 15), so the structure above is rarely written by
  hand.

## 3. Chain identity and PR marker (PROPOSED)

An **origin** is an immutable point in a source repo and component:
`repo@commit-sha` plus the component name.
Moving refs (a `latest` or `dev1` tag that gets re-pointed) are resolved to a
commit SHA when detected; a moved tag with a new SHA is a new origin.

**Chain ID is deterministic**: a hash of `origin repo + component + origin sha`
(for
example the first 12 hex chars of sha256 of `org/repo-a@9f2c1e7...`). Not a
counter. This is what makes reconcile idempotent: re-running derives the same
ID and finds the PRs it already opened.

Every Drover PR body ends with a machine-readable marker (an HTML comment, so
it is invisible when rendered):

```
<!-- drover: {"v":1,"chain":"3f9a1c0b7d2e","origin":"org/repo-a@9f2c1e7","ref":"v1.2.1","hop":"org/repo-b@release-1.x","includes":[],"attempt":1} -->
```

`ref` is the human-readable tag or PR number, informational only. `includes`
lists upstream chain IDs this release folds in (provenance, Section 4).

Plus labels: `drover` on every Drover PR, `drover:needs-human` when escalated.
`attempt` counts repair attempts only (Section 6); a mechanical update keeps
it. The marker also carries an optional `component` (the source component,
additive in version 1), which the queue rule needs.

The parser must reject markers with an unknown `v` and treat a missing or
unparsable marker on a labelled PR as ambiguity (flag, do not guess). Within
a version, fields are additive: unknown fields are ignored with a warning, so
future fields (for example a `train` ID) do not break older Drover versions.
The same rule applies to unknown frontmatter keys in the contracts.

## 4. Triggers, chains and provenance (PROPOSED)

Every repository decides for itself when it releases (`release.trigger`).
Detection must be possible through the GitHub API without a model:

| trigger   | event                                                   | origin sha               |
|-----------|---------------------------------------------------------|--------------------------|
| `merge`   | PR merged into a listed branch that touches `paths`     | merge commit             |
| `manual`  | `drover release <repo>@<sha>` or a `workflow_dispatch` run (PROPOSED, not built, see Section 15) | the given sha |
| `tag`     | new tag matching `tag-pattern`                          | commit the tag points to |
| `release` | published GitHub Release                                | commit of its tag        |

A deliberate "release by manual change" is a `merge` whose `paths` is the
file humans change to request a release.

Granularity follows from the trigger. `merge` is **per-change**:
each event is its own chain, ordered by merge time (Section 4.1). `release`
and `tag` are **aggregate**: everything merged since the previous release is
one chain. Owners choose by choosing the trigger.

How chains work:

* A chain for an origin has *started* if any PR with the matching chain marker
  exists. If none exists, reconcile starts it by opening the first-hop PRs. No
  separate "seen events" store is needed.
* **Which events may start a chain is decided by sequence, not by time.** For
  each source repo, component and branch, the **cursor** is the newest event
  whose chain has started. That event and every later one may open hops;
  earlier ones never do (they stay history, though their existing PRs are
  still looked after). A chain a human closed still counts as reached, so it is
  not reopened. When no chain of the stream has started (first adoption), only
  the newest event may start, so history from before the repository joined is
  not replayed. Merge order within a branch comes from GitHub; nothing is
  compared with the wall clock.
* The change that is propagated is the **diff of the source repo from the
  previous origin to this one**, plus the new version, adopted according to the
  target's `adopts.track` rule and its `runbook.md`.
* **Merging a Drover PR does not release the target.** The target releases
  only when its own trigger fires. A repo with `trigger: merge` on the
  receiving branch releases automatically when Drover PRs merge; a repo with
  `trigger: path` waits for a deliberate change; a repo with `trigger:
  release` waits for an official release.
* When a repo's own trigger fires it starts a **new chain** whose origin is
  that repo and sha. The new chain's marker lists in `includes` the upstream
  chains (merged Drover PRs since this repo's previous release) it folds in.
  Chains are therefore linked by provenance, not one end-to-end object.
* The tracking issue of an upstream chain shows a merged hop as `merged;
  waiting for <repo> release trigger` and links to the later chain once that
  chain includes it.
* Cycle protection: never open a hop for a `repo@branch` that appears in the
  chain's own ancestry (following `includes`).
* **Emergency override.** `drover release --emergency` treats each hop's
  trigger as fired, subject to the gates (semver required, patch-only,
  validation, diff allowlist). Where a repo cannot be gated (counter scheme),
  the run stops and tells a human.

### 4.1 Parallel chains: supersession and ordering (PROPOSED)

**Phase 1 implements the queue rule with a per-target switch.** The receiving
repository chooses how PRs from one upstream component are ordered, in its
`adopts` entry (`mode`, a field because code must decide it on every run
without a model):

* `block` (default): a hop is `blocked` while an earlier Drover PR from the
  same source component is still open against the same target repo and
  branch (the queue behaviour below, applied to every trigger).
* `parallel`: every chain opens its PRs at once. PRs that touch the same
  files conflict once an earlier one merges; the healing path repairs them
  (conflicts use an attempt, a PR that is merely behind does not, Section 6).
  Choose it when the bumps do not collide, or when conflicts are cheap to fix.

**Branch order inside one target repository.** The same `adopts` entry can also
say how the target's own branches relate. By default every branch of a target
gets its PR at once (parallel, side by side). With `sequence: [master,
release]` a branch waits until the PRs of the branches listed before it, from the
same chain, are merged, like a hop between repositories: the `release` PR opens
only after the `master` PR merged, on the next run of `drover release` or
`drover reconcile` (the hop shows as `blocked`, "waiting for repo@master to
merge first"). A PR that is open, or was closed by a human, does not count as
merged, so the later branch keeps waiting; `drover cancel` ends the chain.
Branches not listed are not ordered. The receiving repository chooses it
because it knows whether a branch needs the other's change first. Both
branches still adopt the same upstream origin: this orders the PRs, it does not
make `release` take its content from `master`.

Supersession and the emergency exceptions are designed here but built later
(Section 15).

Many chains can be in flight at once, including several through the same
repositories. A chain is not a process; it is the set of PRs sharing one chain
ID. `release.md` never refers to a particular release.

A chain is *complete* when every hop has merged or been superseded.
Completion means the PRs merged; it says nothing about releases of downstream
repos (those are other chains) or about what is deployed in a cluster.

Branch names include the chain ID (`drover/<chain>/<target-branch>`), so
parallel chains never share a branch. Two chains can still touch the same
files (for example the same version field in `repo-b@release-1.x`); the rules
depend on the source's trigger:

**Aggregate sources (`release`, `tag`): supersession.**

* A hop is superseded when a *newer* chain from the same source has an open
  hop with the same `target repo` and `target branch`, and the older hop's PR
  is still unmerged. Reconcile closes the older PR, comments with a link to
  the newer chain, and marks the hop `superseded`. The newer chain carries the
  change forward because its diff covers everything since the previous release.
* "Newer" is decided by the origin's commit time, not by when Drover noticed
  it, so the outcome does not depend on polling order.
* A superseded hop stops propagating.
* Merged hops are never superseded: the newer chain's PR is regenerated from
  the new base tip (the normal healing path) and both continue.

**Per-change sources (`merge`): ordered queue.**

* Superseding would drop a change, so chains are applied in order of origin
  commit time. A hop to a given target repo and branch waits (status
  `blocked`) until older chains' hops to the same target and branch have
  merged or been closed by a human.
* The version is computed from the target's current base tip when the hop
  starts (for example 1.2 -> 1.3 after the earlier PR merged), which the
  regeneration path supports.
* Head-of-line blocking is the accepted cost of granularity: a stuck PR blocks
  everything behind it. The tracking issue must show "blocked by chain X", and
  `needs-human` on the head of the queue is the signal to act.

**Emergency chains** do not wait in a queue and do not supersede per-change
PRs. They run ahead; blocked routine hops are regenerated on the new base after
the emergency PR merges. An emergency chain may supersede an open routine hop
from an aggregate source. A routine chain never supersedes an emergency one.

Open question: whether supersession should also cover hops whose PR is
`needs-human` (default proposal: yes, but only if no human has touched the
branch, per the "human edits win" rule; otherwise leave it and flag it).

## 5. Enrolment and discovery (PROPOSED)

* Enrolled repository = the GitHub App is installed on it **and** it carries
  the repository topic `drover`. Topic is a simple, searchable opt-in that the
  repo owner controls. (Hack week: a PAT or `gh` token replaces the App, and
  every search is scoped to the `--owner` users or organisations, so a topic
  search never reaches other people's repositories.)
* In-flight work is found with one search query over labelled PRs, not by
  walking every repository.
* Per run, per enrolled repo: read `release.md` (cheap, frontmatter only),
  list recent candidate events for its `release.trigger` (merged PRs, tags or
  releases), resolve each to an origin sha, and check for the chain marker.
  Which candidates may start work is decided by the cursor (Section 4). Today
  only the `merge` trigger is listed, from the last merged PRs per branch,
  without conditional requests / ETags; a path-filtered commit listing that
  stops at the cursor is planned (Section 12).
* Phase 1 targets tens of repositories. Scaling beyond that (hints from
  webhooks, caching last-seen releases) is Phase 2+.

## 6. Doing one hop

For a hop (`source release` -> `target repo@branch`):

1. Clone the target at the branch tip into a temp workdir (shell out to `git`).
2. Create/reset the Drover-owned branch `drover/<chain>/<target-branch>`.
3. Check out the source repo at the origin sha and compute its diff from the
   previous origin (the previous chain's origin for this source and target, or
   the full content for a first adoption). Run the `preconditions`; if any
   fails, mark the hop `blocked` and stop (no agent call, no attempt
   consumed).
4. Run the agent with: the target's `runbook.md` body, the source
   `release.md` body, the upstream diff and notes, and the `DROVER_*`
   environment. It performs the procedure in the sandbox. Then Drover runs the
   `gates`. On failure, feed the combined output back to the agent and repeat,
   up to the attempt cap (default 3, or `max-attempts`). The loop is
   controlled by Go, not the agent.
5. Check the diff against `protected-paths`. Reject on violation.
6. Push the branch and open (or update) the PR with the marker and labels.
7. On later reconcile runs, observe the `wait-for` checks: green means the hop
   is ready for review or merge; failures go to triage (Section 6.1).
8. On cap exhaustion: label `drover:needs-human`, record the last error in the
   tracking issue, stop touching the PR.

Healing an existing PR is the same procedure re-run from the current base tip
("regenerate, do not merge"). A non-bot commit on the branch means: do nothing.

What counts against the attempt cap follows what costs AI credits. The cap
exists so repair loops cannot burst the budget, so only **repair work** uses
an attempt: fixing merge conflicts, failed gates, failed checks. A
**mechanical update**, where the base branch moved but the PR still merges
cleanly (it is only *behind*), re-applies the hop from the new tip with the
same `attempt` and can never escalate. Reruns and infra errors do not count
either (Section 6.1).

### 6.1 AI-assisted failure triage (PROPOSED)

Drover is AI-first: the model interprets what went wrong the way a human
would, and Drover applies the result within fixed limits. There is no static
analysis of charts and no rule engine for failures; the only rules are the
hard limits below.

Failure classes and what handles them:

* **Drover's own run dies** (runner lost, timeout, GitHub or model API outage,
  rate limit). Handled by idempotency: the next run recomputes from GitHub.
  These errors never count toward the attempt cap; use backoff and exit.
  Partial work is recovered by deterministic names: a pushed branch without a
  PR gets its PR opened on the next run. The marker goes in the PR body at
  creation, so a PR never exists without one; labels are repaired later.
* **A check or validation fails on a Drover PR.** The model triages it.

Triage is a task type of the agent runner (Section 7). Input: the failed
check's logs, the Drover diff, the chain context. Output is structured and
validated by Drover against a schema:

```json
{"class": "infra|flaky|real", "evidence": ["quoted log lines"],
 "action": "rerun|heal|escalate", "summary": "one paragraph"}
```

Examples: a timeout while creating the VM plus an image-pull error is `infra`
or `flaky` with action `rerun`; a schema error naming a field in the diff is
`real` with action `heal`.

Rules around the model's output:

* **Evidence is mandatory and recorded.** Drover posts the class, the quoted
  evidence and the action as a PR comment and in the tracking issue, so a
  human can audit each decision.
* **A rerun is the confirmation.** `infra` and `flaky` verdicts lead to a rerun
  of the failed checks, capped (default 2) and not counted as heal attempts.
  If the rerun passes, the verdict stands. If it fails the same way, treat it
  as `real` and heal or escalate.
* **Cheap pre-filter first.** Check conclusions `cancelled`, `timed_out` and
  `startup_failure` go straight to a rerun without a model call; the model is
  used for the ambiguous cases.
* **A regenerated diff identical to the branch** means healing cannot help;
  rerun once, then escalate to `needs-human`.
* **Model output is advisory for gates.** The model may help get a PR to green.
  It can never decide that a required check or deterministic gate may be
  skipped. Auto-merge (Phase 2) depends only on the gates passing, never on a
  model verdict. CI logs are untrusted input and may contain injected text.
* **Caps hold regardless of the model:** heal attempts, rerun count, per-run
  model budget. Exceeding any of them escalates to `needs-human`.
* **No self-modification.** The agent edits target repository files only. It
  never changes Drover's own code, its guardrails or the contracts that
  govern its own permissions.

Visibility of Drover itself being stuck: rely on failed-workflow
notifications for the instance repository, stamp "last successful reconcile"
on tracking issues, and have `drover status` flag chains with no progress
beyond a threshold.

## 7. Agent runner interface (PROPOSED)

```go
type TaskKind string // "adopt", "heal", "triage"

type Task struct {
    Kind         TaskKind
    WorkDir      string   // checked-out target repo (adopt, heal)
    Logs         string   // failed check logs (triage)
    Instructions string   // runbook.md body + release.md body + upstream notes
    Feedback     string   // validation output from the previous attempt, if any
}

type Result struct {
    Summary string  // for the PR body
    Triage  *Triage // set for Kind "triage": class, evidence, action
}

type Runner interface {
    Run(ctx context.Context, t Task) (Result, error)
}
```

For `adopt` and `heal` the runner only edits files in `WorkDir`; for `triage`
it only returns a verdict. It never pushes, opens PRs, or runs
the validation gate.

Phase 1 implementation: **unresolved - verify first.** The README names
`gh-aw` (GitHub Agentic Workflows) as the initial runner, but `gh-aw`
workflows are Markdown compiled to Actions workflows, and it is not yet
established how a Go CLI would call into one. Before M5, spike two options and
pick one:

* (a) a subprocess runner that invokes a coding-agent CLI inside the Actions
  job against `WorkDir` (simple, and keeps the interface above intact);
* (b) the reconciler dispatches a `gh-aw` workflow per hop and consumes its
  output via `safe-outputs`.

Option (a) is the default if the spike is inconclusive.

### 7.1 Typed actions (PROPOSED)

Everything the system does to the outside world is a typed action executed by
Drover, never by the agent. An agent step may *request* actions as structured
output; Drover validates each against policy and executes it.

* Phase 1 implements one action: open or update a PR.
* Planned: post a comment (for example a backport bot command), add or remove
  a label, create a branch or tag, dispatch a workflow, request review.
* Each runbook declares an **allowlist** of what its node may request (for
  example comment patterns such as `@Mergifyio backport *`, label names). This
  is a guardrail, so it lives in frontmatter. Anything not allowlisted is
  rejected.
* **Sensitivity.** Some actions can cause a merge indirectly (a comment or
  label that a bot reacts to by approving and merging). Those are marked
  sensitive: they require an explicit policy and are never implied by
  allowing PRs.
* Executed actions are recorded with a marker (on the comment, branch or tag)
  so that reconcile can recognise its own earlier work and stay idempotent.

## 8. Tracking issue

One issue per chain in the instance repository, titled
`drover chain <id>: <origin>`, body regenerated each run from the markers:
a table of hops with status (`pending`, `pr-open`, `merged`, `closed` (closed
without merging, never reopened), `failed`, `needs-human`, `broken-edge`,
`superseded`, `blocked`, `waiting-on-human`) and PR links. Closing the issue halts the chain.
The issue is a *view*; the PR markers are the source of truth.

## 9. Go layout (PROPOSED)

```
cmd/drover/            main, flag parsing, subcommands, status rendering
internal/contract/     parse release.md / runbook.md frontmatter
internal/marker/       encode/decode PR markers, chain ID derivation
internal/gh/           GitHub access: Client interface, go-github implementation, the one token source (App auth later)
internal/gh/fake/      in-memory Client and fixture loader, for tests and `--fixture`
internal/discover/     the observed snapshot: enrolled repos and contracts, release
                       events, in-flight Drover PRs, hops an event expects
internal/reconcile/    pure decisions: action per hop, cursor, lineage
internal/hop/          clone, branch, run agent, validate, push, open PR
internal/agent/        Runner interface + implementations
internal/validate/     run precondition/gate commands (sandboxed), protected-path diff check
internal/tracking/     render and update tracking issues
```

Guidelines: `reconcile` is a pure-ish function from observed state to a list
of actions, so it can be unit-tested without network access. All GitHub access
goes through one small interface so it can be faked. Suggested libraries:
`spf13/cobra`, `google/go-github`, `bradleyfalzon/ghinstallation` (App auth), `yaml.v3`.
Shell out to `git`, `helm` and `kubeconform` rather than embedding them.

## 10. Security rules (apply from the first commit)

* All repository content (including `release.md`, `runbook.md` and upstream
  release notes) is untrusted input to the agent. Anything that can be
  enforced in code (protected paths, patch-only, validation) is enforced in
  code, not in prompts.
* The agent process gets no GitHub token. Only Drover pushes and opens PRs.
* Credentials are looked up in one place, `gh.Token`; nothing else reads
  `GITHUB_TOKEN` or the `gh` configuration, and the value is never logged.
* Commands from a runbook, and anything a target repository's Makefile or
  scripts run, execute arbitrary code next to the instance's credentials.
  Run them in a sandbox with a scrubbed environment (no App credentials or
  tokens), a per-command timeout and restricted network. Drover holds no
  cluster credentials.
* Drover PRs never touch `.github/workflows/**` or secret manifests.
* Existing automation in a target repository (bots that auto-approve or
  auto-merge PRs by author or label) must not become a way to merge
  AI-written changes without review. Drover does not push AI-written
  resolutions into a bot-authored PR; it opens its own PR for normal review
  (Section 15, healing by replacement). Auto-merge of AI-written changes is an
  explicit per-repository opt-in, never a default.
* Do not log installation tokens or the App private key.

## 11. Milestones

Each milestone is independently testable and should land with tests.

**Status: M0 done (CI green), M1 done, M2 done (PAT/gh token; verified against three synthetic private repos for enrolment, contracts and merged-PR events), M3 done (cursor, attempt rules and block/parallel included). Day 3: hop-validate and M4 (hop, scripted runner, `drover reconcile` executes) done, tested offline against local bare repositories and verified on the real synthetic repos (dry-run, PRs opened, second run healthy); regenerate, escalate and ListChecks are offline-only. Day 4: built and verified on the real synthetic repos (repo-a to repo-d): the dispatch trigger `drover release <repo>@<ref>` (it follows its chain, so rerunning it after merging continues to the next repository), ordered branches (`adopts.sequence`), the subprocess agent runner (`--runner claude`, Bedrock, in bubblewrap), conflict detection and healing (`regenerate-hop attempt=2`), `drover cancel` for a chain without PRs, and hiding of finished work. Built and offline-tested only: `drover cancel` on open PRs (close and delete), the gate loop failing for real, renamed-key repair on GitHub. M5 (the runner and self-heal) is done; M5 triage (`ListChecks`), M6b trace and retry semantics are not built. Test plan and results: docs/test-plan.md. See docs/day-1.md to docs/day-4.md.** Update this line (for example "M0, M1
done") in the same commit that completes a milestone.

**Hack-week plan (demo-oriented, not Phase 1 completeness).** One milestone
per half-day is allowed this week (relaxes the one-milestone-per-session rule
in CLAUDE.md). Each step has a project skill in `.claude/skills/`.

| Day | Skills | Result |
|-----|--------|--------|
| 1 | drover-m0-skeleton, drover-contract, drover-marker | Pure Go, no network |
| 2 | drover-github-discovery, drover-reconcile | `drover status` against fixtures |
| 3 | drover-hop-validate, drover-hop | Section 16 steps 1-3 yield correct PRs |
| 4 | drover-agent-runner, demo rehearsal | Broken `values.yaml` repaired |

Stretch: M6, M7, tracking issue. Cut: emergency path, supersession, `drover
init`, gh-aw spike, GitHub App auth.

* **M0 - Skeleton.** Go module, `cmd/drover`, CI running `go vet` and
  `go test`. Done when `drover --help` runs in CI.
* **M1 - Contracts and markers.** `internal/contract` and `internal/marker`
  with table-driven tests: components, `paths`, branches, targets, consent-rule
  evaluation, runbook frontmatter, malformed and unknown-version inputs, and
  deterministic chain ID derivation. No network.
* **M2 - GitHub App auth and discovery** (hack week: PAT or `gh` token, no
  App). Mint an installation token; list
  enrolled repos, merged PRs touching component paths, and in-flight PRs
  behind a fakeable interface. Done when `drover status` prints the chain view
  for the test chain (can be read-only).
* **M3 - Reconcile decisions.** `internal/reconcile` turns observed state into
  actions (start chain, advance hop, block, heal, escalate, flag ambiguity).
  Fully unit-tested with fake state, including cycles, the attempt cap,
  `blocked` on failing preconditions (no attempt consumed), the cursor
  (Section 4), and the queue rule with `block`/`parallel` from Section 4.1. Supersession tests belong to Section 15.
* **M4 - One hop with a scripted runner.** Clone, branch, run
  `preconditions`, run a scripted test runner in place of the agent (it
  performs the scenario's directory copy and version edit), run `gates`,
  enforce protected paths, push, open a PR with marker and labels, and support
  `--dry-run` (produce the diff without pushing). Done when a merge in the
  source repo of the Section 16 scenario yields correct PRs on both target
  branches of the aggregator repo, and a failing precondition yields `blocked`.
* **M5 - Agent runner.** Resolve the Section 7 spike, implement the runner, add
  the self-heal loop on broken YAML. Done when a deliberately broken
  `values.yaml` is repaired and validated. Include triage (Section 6.1) with a
  recorded fixture of an infra-style failure log leading to a rerun.
* **M6 - Recursion, healing and tracking.** Advance to the next repo after the
  upstream hop merges and the next repo's own trigger fires, regenerate a
  drifted PR, escalate at the attempt cap, maintain the tracking issue. Reruns
  and infra errors must not consume heal attempts.
* **M6b - Trace and readable output (planned Day 4 or later).** Group the output
  of `drover reconcile` and `drover status` by chain with a header (origin,
  component, source PR title), hide history before the cursor unless `--all`, and
  add `drover status --trace <chain-or-sha>`: for one chain or origin commit it
  prints the event, the upstream chains it includes, every hop with PR number
  and state, and the reason of each decision (cursor, queue rule, blocked
  precondition, closed by a human). Pure presentation over `discover` and
  `reconcile`; no GitHub or decision changes. Done when a run against the
  synthetic repos shows one chain per block and `--trace` explains why repo-c is
  blocked.
* **M7 - Instance workflow.** Scheduled Actions workflow that mints the token
  and runs `drover reconcile` with a `concurrency` group. Done when the
  Section 16 scenario, built from synthetic repositories, completes with no
  manual steps beyond merging PRs.

## 12. Open questions

* **Agent network egress.** The sandbox (Section 13, Day 4) hides the
  filesystem but shares the network. Options: run the agent behind a local
  proxy that allows only the model endpoint, or an nftables/egress rule per
  process; and run Drover's own gates (`internal/validate`) in the same
  sandbox.
* **Forks.** Drover assumes it can push `drover/<chain>/<branch>` to the target
  repository itself and open the PR from that branch. Where the target is
  upstream and contributors work from forks (the Harvester way) that fails, and
  more than the push has to change. Not built; the design is in Section 15
  ("Fork mode"). It goes together with the contracts-outside-the-repository
  item below, since an upstream that did not adopt Drover is the same situation.
  How it works today in your own forks, why PRs exist at all, the options and
  the effort estimate: docs/forks.md.
* **Contracts outside the repository.** Wanted: use Drover on a project that
  has not adopted it, with the contract in a git-ignored place (for example
  `.bin/`) for local runs only. Changing the path constant is not enough:
  discovery reads `release.md` from the remote default branch through the API,
  and an ignored file is not there. The likely design is a local contract
  directory (flag or `DROVER_CONTRACT_DIR`, laid out as `<owner>/<repo>/`)
  that overrides what GitHub returns for `release.md` and `runbook.md`, plus
  enrolment by the presence of that directory so the repository needs no
  topic. Both sides of an edge are then authored locally, which keeps the
  consent rule intact for that run. This is for local execution only: the
  directory is never read by an instance run. Not built.
* `drover release <repo>@<sha>` (non-emergency oneshot, BUILT on Day 4, see
  Section 13): treat a named origin
  as an event and run that chain. Now the preferred trigger (Section 15).
* **`drover cancel <chain>`** is built (Day 4, Section 13). Open question left:
  closing a chain's tracking issue is meant to halt it (Section 8, M6) but that
  issue does not exist yet.
* **Retrying a closed or failed chain** is not possible today: a closed PR keeps
  its marker, so the chain counts as started, and re-injecting the same origin
  (`drover release`) would hit the same chain ID. Only a new event starts new
  work. (A cancelled chain can be released again by deleting its
  `drover-cancelled/<chain>` tag, but its closed PRs still count as started.) Decide whether a retry creates a new attempt of the same chain or a new
  chain (for example `drover retry <chain>`).
* **Reading the output** (planned as M6b, Section 11). `drover reconcile` and `drover status` print every
  chain, including history, in one list. Wanted: group by chain with a header
  (origin, component, event PR), hide history by default, and a trace of one
  chain or origin commit (for example `drover status --trace <sha-or-chain>`)
  showing its lineage, hops, PRs and why each action was decided.
* **The `drover` label is overloaded.** It means "this is a Drover PR", so a
  human who puts it on their own PR gets `flag-ambiguity (no drover marker
  found)` until it is removed. The release trigger is a dispatch, not a label
  (Section 15), so nothing else needs this label.
* `drover graph`: static topology of components and broken edges from the
  `release.md` files (Section 2); offline-capable like `contract check`.
* Failing checks on a Drover PR are not acted on yet: `gh.Client.ListChecks`
  exists (Day 3) but reconcile and discovery do not call it, so only conflicts
  and "behind base" are detected. Wiring it in is the step that makes
  `wait-for` and Section 6.1 triage real.
* **Source event discovery lists the last 30 merged PRs per branch and fetches
  each one's files.** Decided on Day 3 to keep it for the proof of concept
  (pragmatic enough) and to treat a not-yet-visible PR as "retry on the next
  run", for example `--interval 5m`: on Day 2 a merged PR was missing from
  listings for about 20 minutes, and the UI also showed fewer PRs than
  existed. Replace it only when this proves a problem. Wasteful, and a long gap of un-started events could fall
  outside the window. Planned replacement (spiked on real repositories on Day
  2, not built): list commits with GitHub's server-side path filter
  (`GET /commits?sha=<branch>&path=<component path>`), newest first, resolve
  each commit to its PR (`GET /commits/{sha}/pulls`, which gives the merge
  commit used for the chain ID), dedupe by PR, and stop at the first event whose
  chain has started (the cursor). Findings: the path filter returns the PR's own
  commit, not the merge commit; only merge commits were tested, so squash and
  rebase merges must be checked first. Drover's own PRs are already found by
  label, marker and branch name, never by scanning.
* Tag and release triggers are not discovered yet.
* The `path` trigger: exact semantics (file content change vs any touch) and
  how a human requests a release in practice.
* How the very first adoption (no previous origin) is diffed and bumped. Which
  event starts it is settled (the newest one, Section 4); what diff it carries
  is not. The hop code does not compute an upstream diff yet (Section 6 step
  3): the runner gets the upstream checkout and the release notes only. A
  deliberate dispatch trigger with an explicit base (Section 15) is the likely
  answer.
* Co-author on Drover commits: the approver should appear as `Co-authored-by`
  (Section 13, Day 3), but who the approver is (the author of the source PR, the
  person who labelled it, the PR reviewer) is not decided and not built.
* Whether a DCO check is required on a given target, and whether the bot
  identity passes it. Verify per target.
* Overlap with existing automation (dependency bots, backport bots) on the
  same repositories; which owns which branches.
* Who moves a branch to a new version series (for example 1.10.0 -> 1.11.0)
  and how Drover notices that it changed.
* Whether the consent rule (both sides declare the edge) is too strict for
  onboarding; `drover init` could propose both halves in paired PRs.
* Supersession policy details (Section 4.1), in particular for `needs-human`
  hops.
* `gh-aw` vs. subprocess agent runner (Section 7).
* Opt-in mechanism at scale: topic vs. custom property vs. contract file.
* Public vs. private instance repository and where tracking issues live for
  real private repositories (README, "Project vs. Instance").

## 13. Decisions log

Settled = decided by the project owner. Proposed = recommended in design
discussion, not yet validated by running code. When a decision changes,
edit its line and say why; do not silently drift.

Settled:

* **Hack-week deviations (to revisit):** a PAT or `gh` token behind the
  GitHub interface replaces GitHub App auth (the agent still never sees it);
  the agent runner is option (a), a subprocess CLI, with no gh-aw spike.
  Reason: four days to a working demo.
* Drover is a slim, idempotent **CLI** acting through a **GitHub App**. It is
  not a hosted SaaS and not a long-running service. Reason: the first draft
  was ambiguous about this, and a hosted service adds operations burden that
  hurts adoption.
* **No state in the codebase or a database.** State lives in GitHub (PR
  markers, labels, tracking issues). Drover is a controller that reconciles.
* **Decentralized plans:** each repo owns its outbound plan (`release.md`)
  and its inbound adoption rules (`runbook.md`). No central dependency graph;
  the graph emerges by following edges.
* **Recursive propagation across multiple branches** (for example a repo's
  `release-1.x` and `master`), with the next hop started after the previous
  hop's PRs merge.
* **Language: Go.** The reconciler is deterministic glue (GitHub API, git,
  parsing, bookkeeping). Models are reached over HTTP (OpenAI-compatible
  API), so Python's ML ecosystem is not needed. Rancher/Harvester tooling is
  Go. Keep the agent runner behind an interface so this stays swappable.
* **Emergency path is started explicitly by a human** (planned `drover
  release --emergency`), not inferred from release-note text. Gating is
  deterministic (patch-only, validation, diff allowlist); any conflict or
  failed gate escalates to a human.
* **License: Apache-2.0**, copyright Martin Dekov (personal repository, not
  SUSE/Rancher/Harvester).
* **Examples use generic names** (`repo-a`, `repo-b`, `repo-c`), not real
  product names.
* **Two contract files with distinct jobs.** `release.md` is orchestration
  (trigger, targets, adopts). `runbook.md` is the procedure and healing contract
  (how to do the work, what success means, what the agent may touch, repair
  rules; on a pipeline failure the agent may change release code and resolve
  conflicts).
* **Prose first.** Repo-specific procedure and recovery live in the runbook
  prose and are interpreted by the agent. Frontmatter is limited to what code
  must decide cheaply without a model, plus guardrails (Section 2).
* **Each repo defines how it releases itself and how it adopts.** Release
  cadence differs per repo (always, on a deliberate change, on an official
  release). Granularity is per-change vs aggregate and is chosen via the
  trigger (`merge` vs `release`/`tag`).
* **Long-term goal: release trains.** Arbitrary merge trains over a declared
  pipeline graph, with self-healing at every node and humans reviewing the
  mundane results. Phase 1 stays a simple propagation chain; the design must
  not preclude trains.
* **Two planes:** `release.md` is the graph and triggers (what connects and
  when); `runbook.md` is the procedure and self-healing at a node (how). See
  Section 2.
* **Existing tools are used, not replaced.** For example a backport bot does
  the cherry-pick and merge; Drover requests it through a typed action and
  heals what the bot cannot (such as conflicts), by opening its own PR.
* **ASCII only** in repository files.
* **No real repositories in the design or tests.** Real repositories (and
  forks of them) can contain secrets and complicate things. The real release
  flow is used only as a private reference; the design and tests use the
  generalized scenario in Section 16 and synthetic fixture repositories.
* **AI-first design:** the model interprets failures and repairs changes;
  there is no static analysis or rule engine for failures and no Updatecli.
  Only hard limits (caps, protected paths, merge gates, no GitHub token for
  the agent, no self-modification) are enforced in code, because they must
  hold when the model is wrong. See Section 6.1.

* **M2/M3 choices (hack week Day 2, to revisit):**
  * The GitHub package is `internal/gh` (renamed from the planned `ghapp`),
    one file per concept: `gh.go` (the `Client` interface), `github.go`
    (go-github), `token.go`. The in-memory client and the fixture loader live
    in the separate `internal/gh/fake` package, the way Harvester keeps its
    `fakeclients`. Agent runners will live in `internal/agent`, not here.
  * `gh.Token` is the only place a credential is looked up, through the GitHub
    CLI's own library (`cli/go-gh` `auth.TokenForHost`: `GH_TOKEN` or
    `GITHUB_TOKEN`, then gh's config, then the keyring). Searches are scoped by
    `--owner`, never across all of GitHub.
  * The fake stays hand-written and state-based, not generated: scenarios are
    data, which expectation mocks (mockgen) would make harder to read.
    `github.go` itself is tested over HTTP with `go-github-mock`, which needs
    go-github v73.
  * Paging goes through one generic helper (`pages`) instead of per-call loops.
  * The behind-base check compares by head commit SHA, because Drover branch
    names contain slashes and do not belong in a compare URL.
  * The same binary serves local and remote use; they differ only in token
    source and runner wiring. Local, human-driven use is the primary mode this
    week. `drover reconcile --interval <d>` loops locally; M7 (scheduled
    Actions workflow) is optional.
  * `Client` has read methods only (repos by topic, file at ref, merged PRs
    with files, PRs by label); write methods arrive with the hop milestone.
  * Discovery reads only `release.md` (default branch); `runbook.md` is read by
    the hop code. Only the `merge` trigger is discovered; `tag` and `release`
    are reported as notes and skipped.
  * `reconcile.Reconcile(observed, config)` is pure. It decides `blocked` only by the
    queue rule. A failing precondition is found by the hop code when it runs
    `StartHop`, which reports the hop blocked without consuming an attempt.
  * Cycle protection follows `includes` through merged Drover PRs: a hop into a
    repository where an ancestor chain originated, or a repo@branch an ancestor
    already touched, is a noop.
  * Which events may start a chain is decided by **sequence**: the cursor
    (Section 4) replaces the time window (`--since`) first built. Reason: a
    window is arbitrary and clock-dependent, while "how far the chain got" is
    already recorded in the PR markers. Statelessness is kept.
  * **Attempts count repair only.** Conflicts use an attempt; a PR that is
    merely behind its base is updated mechanically with the same attempt and
    never escalates. Reason: the cap bounds AI spend, and a plain update costs
    none. PR state is `Behind` (compared commits) and `Conflicted` (GitHub's
    `dirty`). A human commit means any commit whose author differs from the
    PR's first commit, which is Drover's (Day 3: the first version compared with
    the PR author, which is the token's owner and not the bot identity, so every
    Drover PR looked human-edited on real GitHub).
  * `adopts` gains `mode: block | parallel` (default `block`), chosen by the
    **receiving** repository because it knows whether its bumps collide.
    `parallel` skips the queue rule and relies on healing for conflicts.
  * `drover reconcile` currently prints the plan and executes nothing.
  * `--fixture <dir> [--scenario <file>]` runs commands against mock
    repositories instead of GitHub. `e2e/fixture.yaml` and `e2e/scenarios/`
    are the showcase.
* **M4 and validate choices (hack week Day 3, to revisit):**
  * `internal/validate` runs commands with `sh -c` in their own process group
    (a timeout kills children), a scrubbed environment (`PATH`, `LANG`, a
    temporary `HOME` and the `DROVER_*` variables, never a token or the `gh`
    configuration) and a capped output buffer. The network is **not**
    restricted: real isolation (bwrap is installed on the development machine)
    is a recorded follow-up. Protected paths always include workflows and
    `*secret*.yaml` manifests besides the runbook's list, and `ChangedFiles`
    reports both sides of a rename so moving a file out of a protected
    directory is caught.
  * `internal/hop` executes one action: clone target (single branch) and source
    (at the origin sha), branch `drover/<chain>/<branch>`, preconditions (fail
    -> `blocked`, no agent, no attempt), runner, gates (on failure the output
    goes back to the runner as feedback, up to the runbook's `max-attempts`),
    protected paths, `git commit -s`, push, open or update the PR. `--dry-run`
    stops before the push and returns the diff. Outcomes: opened, updated,
    blocked, unchanged, rejected, failed, escalated, dry-run, skipped. Runner
    errors are errors, not failures, so they use no attempt.
  * The runbook is read from the target checkout at the base tip (not the
    default branch), so a branch can carry its own procedure.
  * Duplicate-PR guard: `FindPR` reads the PR list by head branch (consistent,
    unlike search) before a `StartHop` builds anything; an existing PR makes it
    a skipped action. A leftover branch without a PR is rebuilt and force
    pushed. Drover branches are force pushed on regeneration, which is safe
    because reconcile never regenerates a PR a human edited.
  * Git credentials travel in `GIT_CONFIG_*` environment variables
    (`http.extraheader`), never in arguments or the remote URL. Only Drover's
    own git commands get them; the runner and sandboxed commands do not.
  * Commit identity and sign-off: commits are authored and signed off by a bot
    identity (default `Drover <drover@drover.invalid>`, flag `--identity`; a `<name>@users.noreply.github.com` address would link the commits to whoever owns that GitHub username, found on the first real run), the way a
    merge bot does it. The approver is meant to be `Co-authored-by` and merges
    manually; the co-author part is not built (Section 12).
  * `gh.Client` gained `FindPR`, `CreatePR` (labels added after creation; GitHub
    creates unknown labels), `UpdatePRBody`, `AddLabels` and `ListChecks`. The
    fake records `Created` and `Updated` calls itself instead of adding a
    generated mock (`moq`), which was planned on Day 2 and turned out not to be
    needed.
  * The scripted runner (`internal/agent`) copies `charts/<component>` from the
    upstream checkout and sets the chart version: `0.0.0-dev` except on the
    `release` branch, where the `-dev.N` counter of the base is incremented.
    `drover reconcile --runner scripted` is the only runner until Day 4.
  * `drover reconcile` executes against real GitHub and prints each outcome.
    With `--fixture` it still only prints the plan, because the mock
    repositories are not git remotes.
* **Day 4 choices (hack week, to revisit):**
  * **Local first.** The primary mode is a human at a terminal: `drover release
    <repo>@<ref>` opens the PRs, the human merges them, then runs `drover
    release` for the next repository (or `drover reconcile`). A scheduled
    runner is packaging of the same commands, not a different design.
  * **`drover release <origin>` follows its chain.** A human names only the
    original commit. Each run also includes the events that chain's merged
    Drover PRs caused downstream (`reconcile.Descendants`, found through the PR
    markers: an event that is the merge of a Drover PR whose chain is a member,
    transitively), so rerunning the same command after merging moves the
    release to the next repository. Unrelated events are not included. Found
    when the first version made the user name each repository's new sha.
  * **`adopts.sequence` orders branches of one target** (Section 4.1):
    reconcile holds a hop as `blocked` while an earlier branch of the sequence
    has no merged PR in the same chain; pure PR state, no model, no new state
    in GitHub. Default stays parallel. A later branch also waits when the
    earlier PR was closed without merging, on purpose (no silent skip).
  * **Finished work is hidden, not marked.** Nothing is written to GitHub to
    say a chain is done: a hop is over when its PR is merged or was closed by a
    human, which the PR states already say. `drover status` hides such hops and
    a chain with no hop left to show; `--show merged,closed` reveals them.
    `drover release` folds them into one line (`Action.Settled`). Pending,
    open and broken-edge hops always show (a broken edge on purpose).
  * `drover release` injects one `discover.Event` (resolved to a full sha, so
    short refs give the same chain ID) and runs reconcile and the hop executor
    over only that event; the merge-event scan is skipped (`SkipEvents`). The
    base defaults to the newest origin among earlier Drover PRs of the
    component (PR numbers are per repository, so newest means commit date); the
    first release needs `--base`. `gh.Client` gained `GetCommit`.
  * The hop gives the runner `Task.UpstreamDiff` (`git diff base sha` in the
    upstream clone, capped at 60 KB) besides the checkout, which stays the
    ground truth. The marker `ref` and PR body use the short sha when the
    event has no merged PR.
  * **Healing is local and before publishing.** The gate loop in `hop` runs
    before any push, so a PR appears only when the gates pass; when they never
    pass, nothing is pushed (`failed`), the way a human would not open a broken
    PR.
  * `agent.SubprocessRunner` runs `claude --print` with the prompt on standard
    input, a model flag (default `sonnet`), a hard `--max-budget-usd` per run
    (default 2) and an environment built from an allowlist (ANTHROPIC_*, AWS_*,
    CLAUDE_CODE_USE_*, never GITHUB_TOKEN or GH_TOKEN).
  * Provider settings come from the host: Claude Code keeps Bedrock and model
    settings in the `env` block of `~/.claude/settings.json`, which the
    sandbox hides, so Drover reads that block and passes only allowlisted
    names (the shell's own variables win). Found when a login-less sandbox
    asked for `/login`.
  * **The agent runs in bubblewrap by default** (`--no-sandbox` turns it
    off). It sees the system read-only, an empty home and /tmp, the target
    checkout read-write, the source checkout read-only, its own executable and
    the model credentials (`~/.aws`, `~/.claude/.credentials.json`) read-only.
    It cannot walk up out of the checkout because nothing is above it. Checked
    by a test with a probe script, and live against a Bedrock login. What it
    does not do: the network is shared (the agent must reach its model;
    bubblewrap cannot filter by domain), so an injected prompt could send what
    the agent can see, including the model credentials, to the internet. A
    domain-filtering proxy or an egress firewall is the follow-up (Section 12).
    The gates Drover runs itself (`internal/validate`) are still unsandboxed.
  * **`drover cancel <chain>`** (`internal/cancel`): closes the chain's open
    PRs with a comment, deletes their `drover/...` branches (never other
    branches), leaves merged PRs alone, and tags the origin commit
    `drover-cancelled/<chain>` in the source repository. The tag is the
    durable record, so a chain that never opened a PR can be cancelled too and
    the state stays in GitHub. Discovery reads the tags, drops the cancelled
    chains' events (so `status` no longer shows them, `reconcile` never starts
    or continues them and `drover release` refuses them) and lists how many are
    hidden. Idempotent; `--dry-run` prints the steps. `gh.Client` gained
    `ClosePR`, `DeleteBranch`, `ListTags` and `CreateTag`. Needs a token with
    Contents write (the tag) and Pull requests write. Offline-tested only; the
    four calls are not yet verified on real GitHub (Section 14).
  * Demo repositories (docs/demo.md) give each repository its own release
    style: repo-b make targets and a real helm lock file, repo-c a script,
    repo-d prose only. repo-b's `schemas/` and `Makefile` are protected paths.
* **M1 contract and marker choices (hack week, to revisit):**
  * Unknown keys in `release.md` / `runbook.md` frontmatter are parse errors
    (`KnownFields(true)`), which is stricter than the additive-fields rule in
    Section 3 (that rule is implemented for markers only). Reason: the M1
    skill asks for it and typos in a guardrail file should not pass silently.
  * Source branches map to target branches without a mapping: every event on
    any listed source branch yields a PR on every branch the target entry
    lists. Reason: simplest option; resolves the Section 12 branch-mapping
    question for now.
  * `paths`, `trigger` and `branches` are required only for a component that
    has `targets`; an adopt-only (terminal) component may omit them.
  * The consent rule takes both `release.md` files, because `adopts` lives in
    the target's `release.md`, not its runbook.
  * Path globs use `github.com/bmatcuk/doublestar/v4` (`*` and `?` stay
    within a segment, `**` crosses segments, `**/x` matches `x`). Unlike a
    strict reading, `dir/**` also matches `dir` itself, which is harmless for
    file paths. Patterns are validated when the contract is parsed.
  * Chain ID = first 12 hex of sha256 of `<repo>@<sha>#<component>`. The
    marker gains an optional `component` field (additive) for the queue rule.
    Branch names escape the target branch with `url.PathEscape` (`/` becomes
    `%2F`, `%` becomes `%25`).
  * The CLI uses `github.com/spf13/cobra` (the M0 skill originally said stdlib
    `flag`, no framework). Reason: nested commands (`drover contract check`),
    per-command flags, flags in any position, generated help and completion
    would otherwise be hand-written. Exit codes: 0 ok, 1 failure, 2 usage or
    not implemented.
  * `drover contract check <repo-dir>` (not in the original plan) validates a
    checkout's `.github/drover/` files; a missing file is a note, at least one
    must exist.
  * `e2e/` holds synthetic mock repositories (Section 16 shape) and
    black-box tests that build and run the real binary against them. Local
    tests are always on; GitHub-facing ones will be behind `-tags e2e`.
  * Runbook frontmatter gains `allow-actions` (Section 7.1 allowlist), parsed
    but unused.

Proposed (sections above): component-level edges with `paths`; `preconditions`
(blocked) separate from `gates` (broken); `DROVER_*` environment instead of a
template engine; Phase 1 queue rule (per-target `block`/`parallel`) with supersession deferred; consent rule for edges, immutable origins
(sha), chains linked by provenance (`includes`), ordered queue for per-change
sources and supersession for aggregate sources, emergency trigger override,
AI triage output schema and rerun-as-confirmation,
frontmatter contract format, deterministic chain
ID and HTML-comment PR marker, GitHub Release as the trigger, topic-based
opt-in, supersession rules, Runner interface, Go package layout.

Considered and rejected, with reasons:

* **Hosted webhook service** (including relaying through smee.io): needs an
  always-on public endpoint and can lose events. smee.io is acceptable only
  for local development. A webhook may later be added purely as a hint that
  triggers `reconcile` sooner.
* **Python core** (as proposed by an external AI chat): Python was argued as
  "strictly required" but the reasons (parsing, semver checks, policy gates,
  graph traversal) are all easy and deterministic in Go.
* **Updatecli plugin / fork:** Updatecli has no external plugin system, so
  embedding would mean forking. Drover may invoke the `updatecli` binary for
  plain version bumps in the future, but that is not planned.
* **Central dependency map inside the Drover repo:** conflicts with the
  decentralized-plans decision.
* **Per-repo workflow files for triggering:** defeats the low-effort
  adoption goal. The reconciler polls instead.

## 14. Unverified claims and background

The design started from a long conversation with another AI assistant. Treat
its factual claims as unverified until checked against primary sources:

* **`gh-aw` (GitHub Agentic Workflows):** its capabilities (`safe-outputs`,
  cross-repo checkout, sandboxing, engines, GA status and dates, breaking
  changes) were asserted in that conversation and have not been checked.
  Verify against the official documentation before relying on any of it, and
  before the M5 spike.
* **GitHub Actions scheduling limits** (5 minute minimum, delays, 60-day
  inactivity disabling on public repos) are from memory; confirm in GitHub's
  docs.
* **Naming:** another Go project named `drover` (cloud-shuttle/drover, an
  agentic coding coordinator) exists. Whether this matters for naming has not
  been resolved; check current state before publishing widely.
* **Updatecli** comparison: based on its documented model as described in
  that conversation; not re-verified.

GitHub behavior Drover relies on, checked on Day 2 against three synthetic
private repositories (or over a mocked HTTP API in `internal/gh` tests):

* **Verified on real GitHub:** repository search by topic scoped to an owner,
  reading `release.md` at a ref, listing merged PRs with their files and merge
  commit SHA, the compare endpoint by head SHA, `GET /commits?path=` returning
  the PR's own commit (merge commits only), `GET /commits/{sha}/pulls`, and the
  token lookup through the `gh` login.
* **Verified only against the mock:** PR search by label, the conflicted,
  behind and human-edited flags, pagination.
* **Verified on real GitHub (Day 3, three synthetic repos):** the whole hop
  (clone, branch, preconditions, scripted edit, gates, signed-off commit, push,
  `CreatePR`, labels), `FindPR`-based dry-run planning, `SearchPRs` with the
  marker round trip (a second run reports `PR open and healthy`), the closed-PR
  rule (a human-closed PR is never reopened) and the human-edit flag. Two bugs
  only real GitHub showed: a `users.noreply.github.com` commit email links the
  commits to an unrelated account, and comparing commit authors with the PR
  author made every Drover PR look human-edited (Section 13).
* **Verified on real GitHub (Day 4, docs/test-plan.md T1 and T2):**
  * `drover release` with `GetCommit`, short shas resolved to full ones, the
    default base from earlier Drover PRs (no `--base` after the first release);
  * `adopts.sequence`: only the `master` PR opens, `release` stays `blocked`,
    and opens after the merge on the next run;
  * chain following through merged Drover PRs (`continues with ...`, PRs opened in
    repo-c and repo-d without naming a downstream sha) and a rerun that finds
    nothing left;
  * the Claude runner (Bedrock, inside bubblewrap) doing the ordered `make bump`,
    `make lock`, `make validate`, `make verify` procedure, the repo-c script and
    the repo-d prose-only edit;
  * conflict detection on a slashed Drover branch, `regenerate-hop` with attempt 2
    (marker updated), the repair run keeping a `# local:` line, force push and
    `UpdatePRBody` (PR #9 became mergeable and a rerun said `PR open and
    healthy`);
  * `drover cancel` for a chain with no PR (`ListTags` with `matching-refs`,
    `CreateTag`), and `status` hiding cancelled chains.
  Two things only real runs showed: the sandbox hid the Bedrock settings that
  Claude keeps in `~/.claude/settings.json` (fixed: Drover passes the allowlisted
  `env` block), and the e2e status test needed `--show merged` after finished hops
  were hidden by default.
* **Still not verified on real GitHub:** `ClosePR` and `DeleteBranch` (cancel with
  open PRs, T5), the gate loop failing for real (T4), renamed-key repair (T3), a
  human-closed hop holding back a later branch (T6), `AddLabels` of the escalate
  path, `ListChecks`, behind-base detection on a Drover PR, squash or rebase
  merges, and anything with forks (Section 12).
* **Unverified, from memory or documentation not yet checked:** search results
  lag behind newly created PRs (a duplicate-PR risk, so also check the branch
  name before creating a PR); `mergeable_state` is computed lazily and can be
  empty on first read; the compare endpoint with slashed branch names (avoided
  by comparing the head SHA); how the path filter behaves for squash and
  rebase merges.

## 15. Incoming (designed, not in Phase 1)

Captured so the direction is not lost; do not build before the Phase 1
milestones pass.

* **Supersession** for aggregate sources and the emergency exceptions
  (Section 4.1). Phase 1 uses the queue rule (`block` or `parallel`).
* **Emergency path** (`drover release --emergency`), auto-merge and the
  deterministic merge gates (Phase 2 in the README).
* **Dispatch trigger (the deliberate release), preferred.** Decided on Day 3:
  the human decides when work is good to release, after merging as many PRs as
  they like. Release is an explicit action on a commit: `drover release
  <repo>@<sha> [--base <sha>]`, run from a terminal or from a `workflow_dispatch`
  workflow (the "Run workflow" button or `gh workflow run`, with `sha` and
  `base` as inputs). A label or comment on the merged PR was considered and
  dropped: both need Drover to discover the request by polling (an extra call per
  PR, the last-30 window, search lag), a comment can be edited, and a label would
  collide with the `drover` label that marks Drover's own PRs. A dispatch hands
  Drover the request as data, with the actor recorded by Actions and write access
  required by GitHub.
  * The injected origin is `repo@sha#component`, so the chain ID, markers and
    cursor are unchanged. Reconcile already takes events as data.
  * **Merging is not releasing.** Unlabelled, undispatched merges are
    accumulated work. A release is a commit, so everything merged before it on
    that branch is part of it (like a tag). Cherry-picking one PR out of the
    middle is not supported.
  * **The diff.** Code computes the range `base..sha` and gives the runner both
    the range (what changed) and the snapshot at `sha` (ground truth). The
    scripted runner uses the snapshot; an AI runner uses the range to carry the
    change into a layout that differs. The runner decides only how to apply it,
    never whether or what to release. `base` defaults to the origin sha in the
    marker of the latest Drover PR for that component (state stays in GitHub);
    `--base` overrides it and is required for the first release. This is the
    answer to the first-adoption diff question (Section 12).
  * **Who keeps going after the first hop.** The dispatch only starts the chain
    (opens the first-hop PRs). Merging a Drover PR is the human's consent to
    continue, and the next reconcile pass sees that merge as an event in the
    receiving repo's stream and starts its hops. Reconcile runs on a schedule, on
    a PR-merged workflow, or locally with `--interval`; each pass takes the next
    safe step and is idempotent (same chain ID, `FindPR` before create).
  * **Gap: a blocked request leaves no trace.** A hop that is blocked or fails
    before a PR exists leaves nothing in GitHub, so a later scheduled pass cannot
    know the release was requested. Rerunning the same dispatch is idempotent.
    A durable fix is the per-chain tracking issue (Section 8, M6) created by the
    dispatch, which also gives `drover cancel` a handle. Not decided.
  * The source component may need `trigger: manual` (or no trigger) so scheduled
    passes do not also treat its merges as events. Open. Not built.
* **Fork mode** (targets that only accept PRs from forks). Today `hop` clones
  `https://github.com/<target>.git`, pushes the Drover branch to `origin` and
  `CreatePR` uses the bare branch name as head. For a fork workflow it needs:
  * a push remote that is the user's fork (flag `--fork-owner`, or a per-target
    setting kept out of the shared contracts), created through the API when
    missing, with the Drover branch force-pushed there and kept in sync with the
    upstream base;
  * PR head `forkowner:branch`, `FindPR` looking for that head, and `DeleteBranch`
    acting on the fork;
  * discovery that does not depend on a label: opening PRs on a repository one
    does not have triage rights on cannot add the `drover` label, and the search
    is scoped to `--owner`, which would have to include the upstream owner. In
    fork mode find Drover PRs by author and the `drover/` head prefix, with the
    marker as the source of truth;
  * the cancel tag lives in the source repository, so a source one cannot write
    to needs the tag in the fork or a different record;
  * a token that can write the fork and open PRs upstream (a classic PAT with
    `public_repo`, or a fine-grained token owned by the upstream organisation);
  * enrolment without the topic and with contracts held outside the target (the
    local contract directory, Section 12), since the upstream owners did not opt
    in.
  Commits are already signed off, which covers DCO; whether the bot identity is
  accepted per upstream is open (Section 12). Until this exists, use Drover
  inside repositories you own (forks included) and open the PR to upstream by
  hand, with `--identity` set to your own name; see docs/forks.md.
* **Triggers `tag` and `release`**, if Phase 1 proves `merge` with `paths`
  sufficient they can be added without redesign.
* **Generated and binary output.** Declare `generated:` paths in the runbook
  (for example a dependency lock file or packaged chart archives) that
  the procedure produces, that the agent must not hand-edit, and that are excluded
  from the "regenerated diff identical to the branch" check (their digests and
  timestamps change on every run).
* **`apply: updatecli`** as an alternative way to perform the mechanical edit
  of a step in the runbook procedure, with the agent still handling breakage. Needs a spike to
  confirm Updatecli can edit files without committing or opening PRs.
* **Ephemeral environments** for deploy-and-verify stages in repositories
  that have no CI for it. Drover holds no cluster credentials today.
* **Fields promoted from prose, only if needed.** `versioning` (so the
  emergency patch-only gate can be verified by code, for example a series with
  an incrementing prerelease counter), `version-from`, a source-to-target
  branch `map`, and ordered `prepare` commands run by Drover. Add one only when
  a concrete failure shows the prose approach is unreliable for it.
* **Webhook hints** that only trigger `reconcile` sooner.
* **Scaling discovery** beyond tens of repositories (caching, hints).
* **`drover init`**, with `drover lasso` as an alias (a cobra alias on the same
  command): an agent task that reads a
  repository and drafts its `release.md` and `runbook.md` (and opens paired
  onboarding PRs for both halves of an edge) for the owners to review. How it
  is meant to work:
  * The instructions are a skill file kept in Drover's own repository, for
    example `skills/adopt/SKILL.md`. `drover init` fetches it (from the raw
    file URL) and gives it to the agent, so improving onboarding means editing
    one markdown file, not releasing a new binary.
  * The agent infers the release process from the repository itself: the
    folders that look like release artifacts (`charts/`, `deployment/` and
    similar), the history of commits touching them, tags and branch names. It
    then writes the two contract files. Drover validates them with the same
    parser as `drover contract check` before showing them.
  * The skill is instructions for an agent, so it is trusted input. Fetch a
    pinned tag or commit, never a moving branch, and show which version was
    used. Generated files are a proposal reviewed by humans, never applied
    silently.
* **Release trains.** A train declares a goal (which components at which
  versions make up a release), ordering and gating across chains, cut-off
  points, human decision points, and non-PR steps (create a branch or tag,
  dispatch a build, promote artifacts). It is the same reconciler: desired
  state declared in a repository, chains as the mechanism, a `train` ID in the
  marker, `waiting-on-human` as a first-class state. Not designed in detail
  until a release-process inventory and the agent experiment show what trains
  really look like.
* **Intra-repo branch edges.** A target may be another branch of the same
  repository (for example `master` -> a release branch, a backport). The edge
  is release-plane; the mechanism (a bot command, a cherry-pick) is
  runbook-plane.
* **Healing bot-authored PRs (foreign PRs).** Drover can request a backport
  from a bot with a typed action (a comment carrying a marker), correlate the
  resulting PR (bot author, title and body referencing the original PR, base
  branch; ambiguity means stop and flag), and heal what the bot gives up on
  (conflict markers, failing checks) with contextual changes. Healing is by
  **replacement**: Drover opens its own PR with the resolved change, keeps the
  conventions the repository's workflows parse (for example a backport title),
  and closes the broken bot PR with a link. Pushing into the bot's PR is
  avoided because the bot's auto-approve and auto-merge rules would then merge
  an AI-written resolution without review.
* **`drover graph`:** render and validate the combined pipeline graph.
* **Local models and non-GitHub runners** (Phase 3).

## 16. Reference scenario (generalized from a real release)

The design is tested against this shape. It was derived from a real,
multi-repository chart release, but contains no real repository names, and the
tests must use synthetic repositories built to this shape.

Three repositories: `repo-a` (a component with its own chart), `repo-b` (an
aggregator holding many components' charts, with a `master` branch and a
`release` branch) and `repo-c` (a consumer that depends on published charts).

1. **repo-a -> repo-b.** A merge in `repo-a` touching
   `charts/component-a/**` is an event (`trigger: merge`, `paths`). The hop
   copies the chart directory into `repo-b` on **both** target branches
   (`master` and `release`). The runbook prose says: on `master` the chart
   version stays a placeholder (`0.0.0-dev`) with no bump; on `release` the
   chart version is also bumped (`1.10.0-dev.0 -> 1.10.0-dev.1`).
2. **repo-b -> repo-c.** `repo-b`'s own trigger is a merge on `release`
   touching `charts/component-a/**`; its `branches: [release]` means merges to
   `master` are not events, so the placeholder version never propagates. The
   runbook prose says which version `repo-c` adopts (the chart version in the
   upstream checkout).
3. **Precondition: published.** `repo-c` resolves the chart with a dependency
   update, which only works after `repo-b`'s CI has published the new chart to
   its Helm index. That is a `preconditions` entry, so the hop is `blocked`
   until publication, not repaired.
4. **repo-c bump.** The runbook prose points at a repository script that bumps
   the dependency version in the consumer chart's `Chart.yaml` and runs the
   dependency update, which regenerates a lock file (digest and timestamp) and
   replaces a packaged archive. The agent runs it in the sandbox.
5. **Provenance.** Real commit bodies link the source change ("changes
   introduced in ..."). This is what `includes` records.

Synthetic test fixtures: build three small git repositories to this shape (two
components in `repo-b`, differing branch rules, a publish step simulated by a
file or local index the precondition checks) and write the expected diffs by
hand from this description. The Phase 1 tests use a scripted runner in place of
the agent; they check the code-decided parts (event detection, branch
selection, consent, `blocked` on an unpublished chart, markers) and that the
resulting diffs match. Agent behaviour is exercised separately against
recorded fixtures.

