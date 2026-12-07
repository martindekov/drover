# Drover

[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](https://opensource.org/licenses/Apache-2.0)
[![Status](https://img.shields.io/badge/Status-Hack--week%20prototype-orange.svg)](#roadmap)

Drover is an AI-driven release orchestrator that manages recursive, multi-branch Helm chart and container tag propagation across chains of repositories. By combining per-repository **release plans (`release.md`)** with **runbooks (`runbook.md`)**, Drover chains arbitrary components together: it self-heals `helm template` and `kubeconform` rendering errors and routes updates by urgency (human-reviewed PRs for routine releases, gated automated merges for P0 security hotfixes).

Drover is a slim, idempotent CLI (`drover release`, `drover reconcile`) that acts through a GitHub identity. It needs no hosted service and no per-repository pipeline: a repository joins a chain by being enrolled and adding its markdown contracts.

## Current Status

Drover is a working prototype after a hack week (docs: [day-1](docs/day-1.md) to [day-4](docs/day-4.md)). It runs from a terminal with one person in the loop, using a personal token (`GITHUB_TOKEN` or `gh auth login`) in place of the GitHub App. It has been run against synthetic repositories (`repo-a` to `repo-d`) on real GitHub; see [docs/demo.md](docs/demo.md) for the walkthrough and [docs/test-plan.md](docs/test-plan.md) for what was and was not exercised.

What works today:

* **Contracts:** `release.md` and `runbook.md` parsing, strict validation and the consent rule (`drover contract check <repo-dir>`).
* **Discovery and status:** enrolled repositories (GitHub topic `drover`), release events, in-flight Drover PRs and their state (`drover status`). Finished work is hidden; `--show merged,closed` reveals it.
* **Release dispatch:** `drover release <repo>@<ref>` names one commit as the release and opens PRs in every repository and branch that adopts it. Run the same command after merging and it continues to the next repository in the chain.
* **Branch ordering:** `adopts.sequence: [master, release]` makes a later branch wait until the earlier PR of the chain is merged.
* **Hop execution:** clone, preconditions, edit, gates, protected-path check, push, PR with marker and label, `--dry-run`. Nothing is pushed until the gates pass.
* **Agent runner:** a scripted runner (no model) and `--runner claude` (headless Claude Code, run inside bubblewrap, with a budget cap). The agent never receives a GitHub token.
* **Self-healing:** failing gates feed back into the agent before any PR is opened; a conflicting or drifted PR is regenerated from the current base tip (`regenerate-hop`), keeping lines marked `# local:`; the attempt cap escalates to `drover:needs-human`.
* **Cancel:** `drover cancel <chain>` closes open PRs, deletes Drover branches and tags the origin `drover-cancelled/<chain>`, so a chain is never started again.

Not built yet: GitHub App auth, the scheduled `reconcile` workflow, the tracking issue, CI-check triage (`wait-for`), the `tag` and `release` trigger kinds (only `merge` events and the explicit `drover release` dispatch exist), `--emergency` hotfixes, `drover init`, `drover heal`, fork mode, network egress limits for the agent, and `gh-aw`. See the [Roadmap](#roadmap).

```sh
go build -o drover ./cmd/drover
./drover contract check ../repo-b
./drover status --owner <user>
./drover release <user>/repo-a@<sha> --owner <user> --runner claude --dry-run
./drover release <user>/repo-a@<sha> --owner <user> --runner claude
```

## How Recursive Chaining Works

Consider a generic three-tier chain (`repo-a` -> `repo-b` -> `repo-c`):

1. **Component Release (`repo-a`):** A developer updates a chart or image in `repo-a`. Each repository declares in its `.github/drover/release.md` when it counts as released. Today a human names the release commit with `drover release repo-a@<sha>`; a merge that touches the component's paths is also recognised as an event by `drover reconcile`. (Tag and published-release triggers are designed, not built.) Drover reads `repo-a`'s `release.md`, which specifies opening PRs against `repo-b` on both `release-1.x` and `master`.
2. **Adoption & Self-Healing (`repo-b`):** Before opening those PRs, Drover reads `repo-b`'s `.github/drover/runbook.md` to apply the bump, adapt `values.yaml` schemas, and run `helm template` / `kubeconform`. If rendering fails, Drover loops using the `runbook.md` hints until validation passes or the attempt cap is reached.
3. **Recursive Propagation (`repo-b` -> `repo-c`):** Merging the PRs in `repo-b` does not by itself release `repo-b`. When `repo-b`'s own trigger fires (as its `release.md` says), a new chain starts from `repo-b`, linked to the upstream changes it includes. Rerunning the same `drover release repo-a@<sha>` after merging follows the PR markers and continues to the next repository, so you only ever name the original commit. It uses `repo-c`'s `runbook.md` to open PRs against `repo-c` (`release-1.x` and `master`). Propagation continues until it reaches a terminal repository with no outbound targets.

```
[repo-a: release published]
       |
       |--> reads repo-a/release.md (targets: repo-b @ release-1.x, master)
       v
[drover release repo-a@<sha>: hop repo-b]
  1. Applies bump & adapts schemas via repo-b/runbook.md
  2. Runs `helm template` & `kubeconform`
  3. On error --> self-heals using repo-b/runbook.md hints & re-validates
  4. Opens PRs on repo-b (release-1.x & master), marked with chain ID
       |
       |--> (merge the PRs, rerun the same command: it sees them and reads repo-b/release.md)
       v
[drover release repo-a@<sha>: hop repo-c]
  1. Applies bump, validates & self-heals via repo-c/runbook.md
  2. Opens PRs on repo-c (release-1.x & master)
       |
       v
  [Continues while a downstream release.md exists]
```

## Architecture Overview

Drover is organized as two planes. The **release plane** (`release.md`) is the pipeline graph: what connects to what and what triggers each edge, which is where merge-train behaviour lives. The **runbook plane** (`runbook.md`) is what happens at a node: the procedure, how it uses other tools (for example a backport bot), and how it self-heals. Existing tools are used, not replaced.

1. **GitHub identity (access):** The target design is a GitHub App installed on every repository in a chain, as a scoped credential (`contents: write`, `pull_requests: write`) that runs nothing itself. **Today** (hack week) Drover uses a fine-grained personal access token or your `gh` login, scoped to the participating repositories; App auth is the planned swap.
2. **Reconciler CLI (`drover reconcile`, `drover release`):** Idempotent commands that inspect the current state of GitHub and perform whatever work is outstanding. They run on a laptop today; a scheduled GitHub Actions workflow or Kubernetes `CronJob` is packaging of the same commands, not yet built. Missing a run loses nothing; the next run picks up where things stopped.
3. **Decentralized Contracts (`.github/drover/`):**
   * **`release.md` (Orchestration):** Defines when a repository's components count as released (trigger, paths, branches), which downstream repositories and branches receive PRs, and which upstreams it adopts. Both sides of an edge must agree.
   * **`runbook.md` (Working & Healing):** Defines what success means for the repository (validation, required checks), what the agent must not touch, and the rules for adopting changes and repairing failures, including fixing release code and conflicts when a pipeline fails.
4. **Agent runner (pluggable):** The LLM loop sits behind an interface. The hack-week prototype ships a scripted runner (no model) and a subprocess runner that drives headless Claude Code (on Bedrock) inside bubblewrap; `gh-aw` was not adopted. Later phases can add a direct model-API loop or local models.
5. **Dual-Path Routing:**
   * **Routine Releases:** Bumps versions across target branches, adapts schemas, validates templates, and opens cross-repo PRs for human review.
   * **Emergency Hotfixes (`is_emergency: true`, designed, not built):** Started explicitly by a human (`drover release <repo>@<version> --emergency`). Enforces patch-only bumps and deterministic validation gates (`helm template`, `kubeconform`), then auto-merges down the chain. Any conflict or failed gate escalates to a human instead of retrying with relaxed checks.

### Stateless, but with a Holistic View

Drover stores no state of its own. Every run rebuilds the picture from GitHub:

* **The graph:** the App's installations list the repositories; each `release.md` declares its outbound edges. The chain graph emerges at runtime, with no central dependency map.
* **Chain state:** every Drover PR carries a marker in its body and labels, for example `drover-chain: 402`, `origin: repo-a@<commit-sha>`, `hop: repo-b/release-1.x`, `attempt: 1`. Whether those PRs are open, merged or closed tells Drover where each chain stands.
* **Cycle protection:** if a chain ID has already touched a repository and branch, Drover does not visit it again.
* **Visibility:** `drover status` prints the chain view locally (finished work hidden). A tracking issue per chain in the instance repository (every hop: pending, PR open, merged, failed, needs human) is planned but not built; today `drover cancel <chain>` is the way to halt a chain.

### Conflicts and Self-Healing

Self-healing is part of the reconcile loop, not a separate system. (A manual `drover heal <pr-url>` is planned; today rerunning `drover release` or `drover reconcile` heals.)

* **Validation failures** are repaired before a PR is opened, using the repository's `runbook.md` hints. A hop that cannot pass its gates opens no PR and is reported `failed`.
* **Drift and conflicts** (verified on real GitHub: `regenerate-hop attempt=2`) are found on later runs: if an open Drover PR falls behind its base, becomes unmergeable or its checks fail, Drover *regenerates* the bump from the current base branch tip instead of resolving conflict hunks, then validates and force-pushes the Drover-owned branch.
* **Attempt cap:** the attempt count lives on the PR marker and only repair work uses it (fixing conflicts, failed gates or checks), because the cap exists to bound AI spend. A PR that is merely behind its base is updated mechanically and costs no attempt. After the cap (default 3), Drover labels the PR `drover:needs-human`, records the last error in the tracking issue, and stops touching it.
* **Human edits win:** if a non-bot commit lands on a Drover branch, Drover stops modifying that PR.
* **Ambiguity stops the chain:** if markers are missing or inconsistent, Drover flags the hop instead of guessing.

For the full architectural specification and security guardrails, see the **[Agentic Cross-Project Pipeline Blueprint](https://gist.github.com/martindekov/831acc05a9c2b6484a7bc2c943d5b209#file-drover-md)**. The blueprint predates the reconciler model described here and is to be updated.

### Project vs. Instance

This repository plays two roles:

* **The project:** the source code, releases and documentation of the Drover CLI. It is generic and not tied to any particular product or release flow.
* **An instance:** the place where an operator runs Drover. It holds the GitHub App credentials (as Actions secrets), the scheduled `reconcile` workflow, and the chain tracking issues.

One instance serves every repository its App is installed on, across any number of unrelated chains; chains are separated by their `release.md` edges and chain IDs, not by instance. A different organization or team, or a different trust level (e.g. production vs. experiments), should run its own instance with its own App, since the instance boundary is whoever owns the credentials.

In Phase 1 this repository is both project and instance (so far only as a place to run the CLI by hand; no scheduled workflow or App credentials exist yet). Tracking issues list repository names, versions and failures, so a public instance leaks that information; for real private repositories, run the instance from a separate private repository containing only the scheduled workflow and configuration, which downloads a released `drover` binary. This also keeps the App's private key out of the project repository.

## Onboarding a Repository

A repository needs only two things:

1. **Install the Drover GitHub App** on it.
2. **Add the markdown contracts** it needs under `.github/drover/`: `release.md` to say when and how it releases and what it adopts, and `runbook.md` to say what success means and how to repair failures.

No workflow files, dispatch steps or secrets are required in the repository. Today, enrolment is the GitHub topic `drover` on the repository. A planned `drover init` will open a PR that adds starter contracts, which the repository owners then review, since `runbook.md` tells an agent how to edit their charts.

Repositories with required status checks or review rules still apply those rules to Drover PRs. Zero-approval merging (Phase 2.0) additionally requires an explicit, per-repository decision to let the App satisfy or bypass branch protection.

## Repository Contracts

### 1. Orchestration (`.github/drover/release.md`)
Machine-read frontmatter plus free-form notes. A repository lists one entry per component it releases or adopts (an aggregator repository such as a charts repository holds many):

```markdown
---
drover: v1
components:
  - name: component-a
    paths: [charts/component-a/**]   # a merge touching these is an event
    trigger: merge                   # merge | tag | release (only merge is acted on today)
    branches: [release]              # source branches whose events count
    targets:                         # who consumes this component
      - repo: org/repo-c
        branches: [master]           # branches that receive PRs
    adopts:                          # what this component takes from upstream
      - upstream: org/repo-a
        component: component-a
        sequence: [master, release]  # optional: the later branch waits for the earlier PR to merge
---
# Release plan: repo-b

Free-form notes for humans and the agent.
```

### 2. Procedure & Healing (`.github/drover/runbook.md`)
The hard, repo-specific parts are written in prose and interpreted by the agent: which commands run in what order, version and image bumps, what differs per branch, commit conventions and how to fix failures. A little frontmatter holds what Drover must check without a model:

```markdown
---
drover: v1
preconditions:                      # optional: not ready yet => hop waits, not repaired
  - helm show chart component-a --repo https://charts.example.org --version "$(yq .version "$DROVER_UPSTREAM_PATH/charts/component-a/Chart.yaml")"
gates:                              # fast checks Drover runs after the agent
  - helm dependency update .
  - helm template . | kubeconform -strict
wait-for:                           # the repo's own slow CI checks
  - image-build
  - integration
protected-paths:
  - .github/workflows/**
max-attempts: 3
---
# Runbook: repo-b

Copy the chart directory from the upstream checkout into `charts/component-a/`.
On `master` leave the chart version as the placeholder; on `release` also
increment the prerelease counter in `Chart.yaml`. Run `make generate`, then
`make package`. Bump the image tags the chart references. Sign off commits.

If `kubeconform` flags a renamed or deprecated key, inspect the upstream
release diff and migrate `values.yaml` accordingly. If the pipeline fails you
may fix release scripts and resolve conflicts, but do not modify
`.github/workflows/` or secret manifests.
```

The repo-specific procedure can be anything the runbook describes: `make` targets (`repo-b`), a bump script (`repo-c`) or plain prose (`repo-d`). See [docs/demo.md](docs/demo.md) for all of them end to end, and [docs/DESIGN.md](docs/DESIGN.md) for the full contract rules, trigger kinds and how parallel chains are ordered.

## Roadmap

### General Vision
* **Release Trains (long-term goal):** Declare arbitrary pipeline graphs over many repositories, where a node may need one PR, a tag or a branch, and the next repository is released by a code change or a tag change. Drover self-heals problems at every node, so humans only review the mundane results (bumps that need `make X` and a commit) instead of spending developer days on them. Phase 1 starts with simple propagation chains.
* **Recursive Multi-Branch Propagation:** Chain arbitrary repositories (`repo-a` -> `repo-b` -> `repo-c`) across multiple release branches without central DAG configuration.
* **Decentralized Contracts (`release.md` + `runbook.md`):** Keep each repository's release orchestration and its working/healing rules self-contained inside the repository.
* **Low-Effort Adoption:** Joining a chain means installing the App and reviewing two markdown files.
* **Autonomous Self-Healing:** Automatically fix YAML syntax and schema mismatches, and recover from drifted or conflicting PRs, before escalating to a human.
* **Runtime Portability:** Run the same reconciler on GitHub Actions, Kubernetes or a laptop, with a swappable agent runner and local models.

### Phase 1.0: Proof of Concept (hack week covered most of it, by hand and with a token)
* [ ] Create the Drover GitHub App (`contents: write`, `pull_requests: write`) and set up a Drover **instance** (see [Project vs. Instance](#project-vs-instance)): a scheduled workflow that mints an installation token and runs the reconciler. *(Not done: a PAT or `gh` login is used instead.)*
* [x] Implement the reconciler in Go: graph discovery from `release.md` files, PR markers, chain IDs, cycle protection, the attempt cap, and `drover release`/`reconcile`/`status`/`cancel`. *(Done with a subprocess agent runner; `gh-aw` was dropped. The tracking issue and CI-check triage are not built.)*
* [x] Create a synthetic test chain of repositories shaped like a real release flow: an aggregator repo with several components, two target branches with different version rules (optionally ordered), and a publish-step precondition (see [docs/DESIGN.md](docs/DESIGN.md), Section 16). Done as `repo-a` to `repo-d` with three different procedure styles (make, script, prose), run on real GitHub.
* [x] Push broken configurations and verify Drover repairs them using `runbook.md` and propagates PRs recursively. *(Verified: agent repair through the make-based procedure and recursion to repo-c and repo-d. A renamed-key repair on GitHub and a gate that fails for real are still on the [test plan](docs/test-plan.md): T3, T4.)*
* [x] Verify that a drifted/conflicting Drover PR is regenerated. *(Verified on real GitHub.)*
* [ ] Verify the attempt cap escalates to `drover:needs-human` on real GitHub (offline-tested only), and that `drover cancel` closes PRs and deletes branches (offline-tested only).
* [ ] Wire CI check results (`wait-for`, triage of infra-style failures), retry semantics and `drover status --trace`.

### Phase 2.0: Autonomous Production & Emergency Paths
* [ ] **Zero-Approval Hotfixes:** Auto-verify and auto-merge `is_emergency: true` P0 patch bumps recursively across the chain without human intervention. The emergency run is started explicitly by a human.
* [ ] **Guardrails:** Some are built and enforced in code: protected paths (workflows and secret manifests always), gates outside the model, no token for the agent, a bubblewrap sandbox and an environment allowlist. Still open: the patch-only semver check, network egress restrictions for the agent, and sandboxing the gates.
* [ ] **Onboarding:** `drover init` (alias `drover lasso`) to generate starter contracts via PR, and a local contract directory so Drover can be used on projects that have not adopted it. The agent follows a skill file fetched (pinned) from this repository and infers the release process from the target repository's own folders and commit history.
* [ ] **Fork mode:** today Drover pushes to the target repository itself (fork-only setups in repositories you own work); see [docs/forks.md](docs/forks.md).
* [ ] **Multi-Repo Rollout:** Onboard production repositories with standardized `release.md` and `runbook.md` contracts *(gated on the items above succeeding)*.
* [ ] **Optional faster triggers:** a webhook or scheduled workflow that merely triggers `reconcile` sooner. Because reconcile is idempotent, a missed delivery costs nothing.

### Phase 3.0: Portable Runtime & Local Agents
* [x] The agent runner already sits behind an interface (`internal/agent.Runner`) with a scripted runner and a Claude Code subprocess runner.
* [ ] Add implementations for a direct model-API loop and local models served over OpenAI-compatible HTTP (e.g. Ollama, vLLM).
* [ ] Run the same reconciler on self-hosted runners or as a Kubernetes `CronJob`, independent of GitHub Actions.

## Contributing & Issues

If you run into bugs, have architectural feedback, or want to propose improvements, please open an issue in [`martindekov/drover/issues`](https://github.com/martindekov/drover/issues).

## License

Copyright (c) 2026 Martin Dekov.

Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the License. You may obtain a copy of the License at

http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific language governing permissions and limitations under the License.
