# Real-life test plan (hack week, Day 4)

Runs against the four real synthetic repositories (repo-a, repo-b, repo-c,
repo-d), by hand, with Drover and the Claude runner. Each test says what to
run, what you should see and what it proves. Record the result in the table at
the end; failures and surprises go into DESIGN.md Section 14.

Estimated model spend: about 3 to 5 dollars in total (a hop with the agent is
roughly 0.2 to 0.4). `--dry-run` also runs the agent, so skip it where the plan
says so.

Order matters: a second chain from the same component is queued behind an open
PR of the first (block mode), so finish each test's chain (everything merged)
before starting the next, except where a test says otherwise.

## Setup

repo-b must carry `adopts.sequence: [master, release]` on `master` and
`release` (pushed). Rebuild and define the helpers once per shell:

```sh
cd ~/go/src/github.com/martindekov/drover && go build -o drover ./cmd/drover
export OWNER=martindekov
R() { ./drover --owner $OWNER release "$@"; }          # R martindekov/repo-a@$SHA --runner claude
D() { ./drover --owner $OWNER "$@"; }                  # D status, D cancel <chain>

# make one more change in repo-a (a real PR, merged) and print its sha
repoa_change() {   # usage: repoa_change <replicas>
  ( cd ~/go/src/github.com/martindekov/repo-a && git checkout -q master && git pull -q &&
    git checkout -qb "scale-$1" && sed -i "s/^replicas: .*/replicas: $1/" charts/component-a/values.yaml &&
    git commit -qasm "Scale component-a to $1 replicas" && git push -q -u origin "scale-$1" &&
    gh pr create --fill >/dev/null && gh pr merge --merge --delete-branch >/dev/null &&
    git checkout -q master && git pull -q && git rev-parse HEAD )
}
```

Preflight (all must hold before T1):

```sh
D status                      # 4 enrolled, "Chains (0)", finished chains hidden
gh pr edit 4 -R $OWNER/repo-a --remove-label drover   # clears the flag-ambiguity, if still there
gh auth status ; aws sts get-caller-identity --profile bedrock | head -3
```

GitHub can take a while to list a just-merged PR (seen up to 20 minutes on Day
2). If a `continues with` line is missing after a merge, wait and rerun.

## T1: sequential branches, the whole chain (happy path)

Proves: dispatch trigger, branch ordering, chain following, repo-c script, repo-d
prose, stateless rerun, hiding of finished work.

```sh
SHA=$(repoa_change 6); echo $SHA
R $OWNER/repo-a@$SHA --runner claude --dry-run     # spends tokens, pushes nothing
R $OWNER/repo-a@$SHA --runner claude
```

Expect: `start-hop ... repo-b@master` opened and `blocked ... repo-b@release
(waiting for martindekov/repo-b@master to merge first (sequence))`. Exactly one
PR exists. Its diff: `values.yaml` 5 -> 6 only, version stays `0.0.0-dev`,
commit signed off by Drover, label `drover`.

```sh
R $OWNER/repo-a@$SHA --runner claude               # rerun: nothing new
```

Expect: master `noop (PR open and healthy)`, release still `blocked`, no second PR.

Merge the repo-b master PR on GitHub, then rerun the same command.

Expect: the release PR opens: version `1.10.0-dev.N+1`, and `Chart.yaml`,
`values.yaml`, `charts/platform/Chart.yaml` and `Chart.lock` changed. Merge it and
rerun.

Expect: `continues with martindekov/repo-b/component-a at <sha> (merged #N)` and PRs
in repo-c (vendored chart, dependency version, lock, from the script) and repo-d
(`env/prod/component-a.yaml` version and replicaCount, `CHANGELOG.md` line). Merge
both and rerun.

Expect: `Nothing left to do: all N hops are merged or closed.` and `D status` shows
`Chains (0)`; `D status --show merged,closed` shows the chains.

## T2: a conflict that Drover heals

Proves: conflict detection on a slashed Drover branch (never verified on real
GitHub), regenerate with `attempt=2`, the repair prompt, keeping a `# local:` line,
force-push and body update.

```sh
SHA=$(repoa_change 7); echo $SHA
R $OWNER/repo-a@$SHA --runner claude               # master PR only
( cd ~/go/src/github.com/martindekov/repo-b && git checkout -q master && git pull -q &&
  printf 'logLevel: debug # local: investigating an incident\n' >> charts/component-a/values.yaml &&
  git commit -qasm "Raise log level while we investigate" && git push -q origin master )
sleep 90                                           # GitHub computes mergeability lazily
R $OWNER/repo-a@$SHA --runner claude
```

Expect: `regenerate-hop ... repo-b@master #N attempt=2 (conflicts with its base ...)`
then `updated`. On GitHub the PR no longer conflicts, has `replicas: 7` and the kept
`logLevel: debug # local: ...` line, the summary says what was kept, and the marker in
the body says attempt 2. If the first rerun says `PR open and healthy`, wait a minute
and run it again (record that as a finding, not a failure).

Finish the chain as in T1 (merge master, rerun, merge release, rerun, merge repo-c
and repo-d, rerun).

## T3: the agent repairs a renamed key

Proves: the runbook, the protected `schemas/`, the agent's migration, gates that pass
only after the repair.

```sh
( cd ~/go/src/github.com/martindekov/repo-b &&
  for branch in master release; do git checkout -q $branch && git pull -q &&
    echo replicaCount > schemas/component-a.required-keys &&
    git commit -qasm "Platform now requires replicaCount"; done &&
  git push -q origin master release && git checkout -q master )
SHA=$(repoa_change 8); echo $SHA
R $OWNER/repo-a@$SHA --runner claude
```

Expect: the master PR changes `replicas: ...` to `replicaCount: 8` (value kept, key
renamed) and does not touch `schemas/` or the `Makefile`. Finish the chain as in T1.
Afterwards put the schema back (the chart is replaced from upstream every time, so
the rest of the plan works either way):

```sh
( cd ~/go/src/github.com/martindekov/repo-b && for branch in master release; do
    git checkout -q $branch && git pull -q && printf 'replicas\n' > schemas/component-a.required-keys &&
    git commit -qasm "Back to replicas"; done && git push -q origin master release && git checkout -q master )
```

## T4: a failing gate pushes nothing (the `release` hop, free)

Proves: healing happens locally before publishing; a hop that cannot pass its gates
opens no PR. The scripted runner (no model) copies the chart and sets the version
but runs no `make`, so on `master` its result passes (version unchanged), and on
`release` it fails the platform lock check.

```sh
SHA=$(repoa_change 9); echo $SHA
R $OWNER/repo-a@$SHA --runner claude               # master PR (agent)
```

Merge the master PR on GitHub, then:

```sh
R $OWNER/repo-a@$SHA --runner scripted
```

Expect: the `release` hop ends `failed: gates still failing after 3 attempts: gate
"make verify" ... can't get a valid version`, exit code 1, no PR in repo-b for it and
no `drover/<chain>/release` branch (`git ls-remote origin 'drover/*'`). Then:

```sh
R $OWNER/repo-a@$SHA --runner claude
```

Expect: the release PR opens (same chain, nothing left behind by the failed run).
Leave this PR open for T5.

## T5: cancel with open PRs (verifies close and delete on real GitHub)

Proves: `ClosePR` and `DeleteBranch` (not yet verified on GitHub), the cancel tag,
hiding, refusal to release a cancelled chain, a merged PR left alone. Only the tag
part has run for real so far.

```sh
D status                                           # the chain with the open release PR
./drover --owner $OWNER cancel <chain> --dry-run
./drover --owner $OWNER cancel <chain>
```

Expect: `closed martindekov/repo-b#N`, `deleted branch drover/<chain>/release of ...`,
`martindekov/repo-b#M is merged, left as it is`, `tagged ... drover-cancelled/<chain>`.
On GitHub the release PR is closed with the explanatory comment and its branch is gone.
Then:

```sh
D status                                           # the chain is gone; "cancelled chain(s) hidden"
R $OWNER/repo-a@$SHA --runner claude               # must refuse: the chain was cancelled
./drover --owner $OWNER cancel <chain>             # again: harmless
```

## T6: closed means no (optional)

Make a new chain (`repoa_change 10`, release), close the master PR by hand on GitHub
without merging, and rerun the release.

Expect: `closed without merge; a human closed it, not reopening`, and the `release`
hop stays `blocked` (a later branch does not skip a closed earlier one). Clean up with
`./drover --owner $OWNER cancel <chain>`.

## Results

| Test | Result | Notes (what broke, what was slow, cost) |
|------|--------|------------------------------------------|
| T1 sequential chain | passed (Dec 4) | all steps as expected: one master PR, release blocked then opened, repo-c and repo-d PRs, "Nothing left to do" |
| T2 conflict heal | passed (Dec 4) | conflict seen after sleep 90, regenerate attempt=2, PR clean, local line kept, rerun healthy; chain merge steps not run |
| T3 renamed key | not run | |
| T4 failing gate, nothing pushed | not run | |
| T5 cancel with PRs | not run | only the tag part (no PRs) is verified on GitHub |
| T6 closed is final | not run | |

Afterwards: move what is now verified out of DESIGN.md Section 14 "Still not
verified on real GitHub" (`UpdatePRBody`, `AddLabels`, conflict and behind detection,
`ClosePR`, `DeleteBranch`), put failures into Section 12, and have the agent update
docs/day-4.md with the final status.
