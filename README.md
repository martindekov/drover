# Drover

[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](https://opensource.org/licenses/Apache-2.0)
[![Status](https://img.shields.io/badge/Status-POC%20%2F%20Design-orange.svg)](#roadmap)

Drover is an AI-driven release orchestrator that manages recursive, multi-branch Helm chart and container tag propagation across chains of repositories. By combining per-repository **outbound release plans (`release.md`)** with **inbound adoption skills (`skill.md`)**, Drover chains arbitrary components together: it self-heals `helm template` and `kubeconform` rendering errors and routes updates by urgency (human-reviewed PRs for routine releases, gated automated merges for P0 security hotfixes).

Drover is a slim, idempotent CLI (`drover reconcile`) that acts through a GitHub App. It needs no hosted service and no per-repository pipeline: a repository joins a chain by installing the App and adding its markdown contracts.

## How Recursive Chaining Works

Consider a generic three-tier chain (`repo-a` -> `repo-b` -> `repo-c`):

1. **Component Release (`repo-a`):** A developer updates a chart or image in `repo-a` and cuts a release. Drover reads `repo-a`'s `.github/agent-skills/release.md`, which specifies opening PRs against `repo-b` on both `release-1.x` and `master`.
2. **Adoption & Self-Healing (`repo-b`):** Before opening those PRs, Drover reads `repo-b`'s `.github/agent-skills/skill.md` to apply the bump, adapt `values.yaml` schemas, and run `helm template` / `kubeconform`. If rendering fails, Drover loops using the `skill.md` hints until validation passes or the attempt cap is reached.
3. **Recursive Propagation (`repo-b` -> `repo-c`):** Once the PRs in `repo-b` merge, the next reconcile run sees the merge and applies `repo-b`'s `release.md`, using `repo-c`'s `skill.md` to open PRs against `repo-c` (`release-1.x` and `master`). The chain continues until it reaches a terminal repository with no outbound `release.md`.

```
[repo-a: release published]
       |
       |--> reads repo-a/release.md (targets: repo-b @ release-1.x, master)
       v
[drover reconcile: hop repo-b]
  1. Applies bump & adapts schemas via repo-b/skill.md
  2. Runs `helm template` & `kubeconform`
  3. On error --> self-heals using repo-b/skill.md hints & re-validates
  4. Opens PRs on repo-b (release-1.x & master), marked with chain ID
       |
       |--> (a later reconcile run sees the merged PRs and reads repo-b/release.md)
       v
[drover reconcile: hop repo-c]
  1. Applies bump, validates & self-heals via repo-c/skill.md
  2. Opens PRs on repo-c (release-1.x & master)
       |
       v
  [Continues while a downstream release.md exists]
```

## Architecture Overview

1. **GitHub App (identity and access):** Installed on every repository in a chain. It is only a scoped credential (`contents: write`, `pull_requests: write`); it runs nothing itself. Install it only on the repositories that take part.
2. **Reconciler CLI (`drover reconcile`):** An idempotent command that inspects the current state of GitHub and performs whatever work is outstanding. It can run anywhere: a scheduled GitHub Actions workflow in the instance repository, a Kubernetes `CronJob`, or a laptop. Missing a run loses nothing; the next run picks up where things stopped.
3. **Decentralized Skill Contracts (`.github/agent-skills/`):**
   * **`release.md` (Outbound Plan):** Defines what triggers a repository's release and which downstream repositories and branches (`release-*`, `master`) must receive PRs.
   * **`skill.md` (Inbound Adoption & Self-Healing):** Defines how a repository integrates incoming updates, runs repo-specific scripts, and repairs validation failures.
4. **Agent runner (pluggable):** The LLM loop sits behind an interface. Phase 1 uses GitHub Agentic Workflows (`gh-aw`) for sandboxed execution; later phases can use a direct model-API loop or local models.
5. **Dual-Path Routing:**
   * **Routine Releases:** Bumps versions across target branches, adapts schemas, validates templates, and opens cross-repo PRs for human review.
   * **Emergency Hotfixes (`is_emergency: true`):** Started explicitly by a human (`drover release <repo>@<version> --emergency`). Enforces patch-only bumps and deterministic validation gates (`helm template`, `kubeconform`), then auto-merges down the chain. Any conflict or failed gate escalates to a human instead of retrying with relaxed checks.

### Stateless, but with a Holistic View

Drover stores no state of its own. Every run rebuilds the picture from GitHub:

* **The graph:** the App's installations list the repositories; each `release.md` declares its outbound edges. The chain graph emerges at runtime, with no central dependency map.
* **Chain state:** every Drover PR carries a marker in its body and labels, for example `drover-chain: 402`, `origin: repo-a@v1.2.1`, `hop: repo-b/release-1.x`, `attempt: 1`. Whether those PRs are open, merged or closed tells Drover where each chain stands.
* **Cycle protection:** if a chain ID has already touched a repository and branch, Drover does not visit it again.
* **Visibility:** each reconcile run maintains one tracking issue per chain in the instance repository, listing every hop (pending, PR open, merged, failed, needs human). It doubles as an audit trail and as a place to intervene, since closing the issue halts the chain. `drover status` prints the same view locally.

### Conflicts and Self-Healing

Self-healing is part of the reconcile loop, not a separate system (it can also be invoked manually with `drover heal <pr-url>`).

* **Validation failures** are repaired before a PR is opened, using the repository's `skill.md` hints.
* **Drift and conflicts** are found on later runs: if an open Drover PR becomes unmergeable or its checks fail, Drover *regenerates* the bump from the current base branch tip instead of resolving conflict hunks, then validates and force-pushes the Drover-owned branch.
* **Attempt cap:** the attempt count lives on the PR marker. After the cap (default 3), Drover labels the PR `drover:needs-human`, records the last error in the tracking issue, and stops touching it.
* **Human edits win:** if a non-bot commit lands on a Drover branch, Drover stops modifying that PR.
* **Ambiguity stops the chain:** if markers are missing or inconsistent, Drover flags the hop instead of guessing.

For the full architectural specification and security guardrails, see the **[Agentic Cross-Project Pipeline Blueprint](https://gist.github.com/martindekov/831acc05a9c2b6484a7bc2c943d5b209#file-drover-md)**. The blueprint predates the reconciler model described here and is to be updated.

### Project vs. Instance

This repository plays two roles:

* **The project:** the source code, releases and documentation of the Drover CLI. It is generic and not tied to any particular product or release flow.
* **An instance:** the place where an operator runs Drover. It holds the GitHub App credentials (as Actions secrets), the scheduled `reconcile` workflow, and the chain tracking issues.

One instance serves every repository its App is installed on, across any number of unrelated chains; chains are separated by their `release.md` edges and chain IDs, not by instance. A different organization or team, or a different trust level (e.g. production vs. experiments), should run its own instance with its own App, since the instance boundary is whoever owns the credentials.

In Phase 1 this repository is both project and instance. Tracking issues list repository names, versions and failures, so a public instance leaks that information; for real private repositories, run the instance from a separate private repository containing only the scheduled workflow and configuration, which downloads a released `drover` binary. This also keeps the App's private key out of the project repository.

## Onboarding a Repository

A repository needs only two things:

1. **Install the Drover GitHub App** on it.
2. **Add the markdown contracts** it needs under `.github/agent-skills/`: `release.md` if it propagates changes downstream, `skill.md` if it adopts incoming changes (terminal repositories need only `skill.md`; pure sources need only `release.md`).

No workflow files, dispatch steps or secrets are required in the repository. A planned `drover init` will open a PR that adds starter contracts, which the repository owners then review, since `skill.md` tells an agent how to edit their charts.

Repositories with required status checks or review rules still apply those rules to Drover PRs. Zero-approval merging (Phase 2.0) additionally requires an explicit, per-repository decision to let the App satisfy or bypass branch protection.

## Repository Contracts

### 1. Outbound Release Plan (`.github/agent-skills/release.md`)
Placed in any repository that propagates changes downstream (e.g., `repo-a` or `repo-b`):

```markdown
# Outbound Release Plan: repo-a

## Downstream Targets
- **Repository:** `org/repo-b`
  - **Branches:** `release-1.x`, `master`
  - **Trigger Condition:** On chart version bump or tagged release
```

### 2. Inbound Adoption & Self-Healing Skill (`.github/agent-skills/skill.md`)
Placed in repositories that adopt incoming updates (such as shared chart repositories or downstream consumers):

```markdown
# Inbound Adoption Skill: repo-b

## Adoption & Validation Rules
1. Place or update the incoming chart/tag under `charts/<component>/<version>/`.
2. Regenerate repository manifests and preserve branch-specific overrides (`release-1.x` vs `master`).
3. Run `helm dependency update` and `helm template . | kubeconform -strict`.

## Self-Healing Hints
- If `kubeconform` flags a renamed or deprecated key, inspect the upstream release diff and migrate `values.yaml` accordingly.
- Do not modify `.github/workflows/` or secret manifests.
```

## Roadmap

### General Vision
* **Recursive Multi-Branch Propagation:** Chain arbitrary repositories (`repo-a` -> `repo-b` -> `repo-c`) across multiple release branches without central DAG configuration.
* **Decentralized Contracts (`release.md` + `skill.md`):** Keep outbound propagation targets and inbound adoption/self-healing logic self-contained inside each repository.
* **Low-Effort Adoption:** Joining a chain means installing the App and reviewing two markdown files.
* **Autonomous Self-Healing:** Automatically fix YAML syntax and schema mismatches, and recover from drifted or conflicting PRs, before escalating to a human.
* **Runtime Portability:** Run the same reconciler on GitHub Actions, Kubernetes or a laptop, with a swappable agent runner and local models.

### Phase 1.0: Proof of Concept
* [ ] Create the Drover GitHub App (`contents: write`, `pull_requests: write`) and set up a Drover **instance** (initially this repository, see [Project vs. Instance](#project-vs-instance)): a scheduled workflow that mints an installation token and runs the reconciler.
* [ ] Implement `drover reconcile` in Go: graph discovery from `release.md` files, PR markers, tracking issue, and the attempt cap. Use `gh-aw` as the initial agent runner.
* [ ] Create a 3-repo test chain (`repo-a` -> `repo-b` -> `repo-c`) with `release.md` and `skill.md` files across `release-1.x` and `master` branches, installing the App on all three.
* [ ] Push broken YAML configurations and verify Drover catches `helm template` errors, self-heals them using `skill.md`, and propagates PRs recursively.
* [ ] Verify that a drifted/conflicting Drover PR is regenerated, and that exceeding the attempt cap escalates to `drover:needs-human`.

### Phase 2.0: Autonomous Production & Emergency Paths
* [ ] **Zero-Approval Hotfixes:** Auto-verify and auto-merge `is_emergency: true` P0 patch bumps recursively across the chain without human intervention. The emergency run is started explicitly by a human.
* [ ] **Guardrails:** Deterministic gates outside the LLM (patch-only semver check, diff allowlist, `kubeconform`, protected-file blocks), plus agent sandboxing and network restrictions to mitigate prompt injection.
* [ ] **Onboarding:** `drover init` to generate starter contracts via PR.
* [ ] **Multi-Repo Rollout:** Onboard production repositories with standardized `release.md` and `skill.md` contracts *(gated on the items above succeeding)*.
* [ ] **Optional faster triggers:** a webhook that merely triggers `reconcile` sooner. Because reconcile is idempotent, a missed delivery costs nothing.

### Phase 3.0: Portable Runtime & Local Agents
* [ ] Decouple the agent runner from `gh-aw` behind an interface, with implementations for a direct model-API loop and local models served over OpenAI-compatible HTTP (e.g. Ollama, vLLM).
* [ ] Run the same reconciler on self-hosted runners or as a Kubernetes `CronJob`, independent of GitHub Actions.

## Contributing & Issues

If you run into bugs, have architectural feedback, or want to propose improvements, please open an issue in [`martindekov/drover/issues`](https://github.com/martindekov/drover/issues).

## License

Copyright (c) 2026 Martin Dekov.

Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the License. You may obtain a copy of the License at

http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific language governing permissions and limitations under the License.
