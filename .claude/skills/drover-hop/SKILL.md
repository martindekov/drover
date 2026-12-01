---
name: drover-hop
description: Implement internal/hop - clone, branch, preconditions, scripted runner, gates, protected paths, push, open PR, --dry-run, plus the Section 16 synthetic fixtures. Drover milestone M4.
---

# M4 - One hop with a scripted runner

## Read first
DESIGN.md Section 6, 7 (Runner interface only), 10, 16. Requires
drover-contract, drover-marker, drover-github-discovery, drover-reconcile and
drover-hop-validate to be done.

## Build
* `internal/agent`: the `Runner` interface from Section 7 plus a
  `ScriptedRunner` used in tests and the demo (performs the directory copy and
  version edit described in Section 16 from a small Go func or script).
* `internal/hop.Execute(ctx, gh, runner, action)`: clone target at branch tip
  (shell out to git), create/reset `drover/<chain>/<branch>`, check out the
  source at origin sha, run preconditions (fail -> blocked, no attempt, no
  agent), run runner, run gates, loop on gate failure up to the cap, check
  protected paths, commit (`git commit -s`), push, open or update PR with
  marker and labels.
* `--dry-run`: stop before push, print diff.
* Wire `drover reconcile` end to end: Observed -> Reconcile -> Execute.

## Fixtures (testdata/, synthetic only)
Build three git repos programmatically in the test setup (not committed .git
dirs): repo-a with `charts/component-a/**`; repo-b with two components and
`master` + `release` branches; repo-c consuming a chart. The publish step is a
file checked by a precondition. Expected diffs written by hand.

## Tests
Merge in repo-a -> correct diff on both repo-b branches (placeholder version on
master, bumped on release); merge to repo-b master is not an event for repo-c;
missing publish file -> blocked, no commit; protected path touched -> rejected;
dry-run pushes nothing. Use a local bare repo as "remote" and the fake GitHub.

## Your steps
* Push the three synthetic repos to GitHub (script them in testdata or a
  `scripts/seed-demo.sh`), with the `drover` topic and release.md/runbook.md.
* Run `drover reconcile --dry-run`, then for real with your PAT, and check the
  PRs on both repo-b branches.
* Create the `drover:*` labels in the demo repos if the code does not.

## End of session
Update Section 11 ("M4 done"), log deviations in Section 13. Next skill:
drover-agent-runner.
