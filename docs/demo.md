# Demo: releasing across four synthetic repositories by hand

Everything here runs locally, with you in the loop: Drover opens a PR, you
merge it, you run the next command. Nothing runs on a schedule.

```
repo-a --(values.yaml change)------------> repo-b  master + release
                                              |  make bump, make lock, make validate
                                              +--> repo-c  (script: scripts/bump-dependency.sh)
                                              +--> repo-d  (prose only, no tooling)
```

Each repository releases in its own way, written down in its own runbook:

| repo | how it adopts | where the procedure lives |
|------|---------------|---------------------------|
| repo-a | source: a plain `values.yaml` change | nothing to adopt |
| repo-b | copy chart, `make bump`, `make lock`, `make validate`, `make verify` | `.github/drover/runbook.md` + `Makefile` |
| repo-c | run `scripts/bump-dependency.sh` (vendor, bump, refresh lock) | runbook + script |
| repo-d | edit three files by reading the upstream chart | runbook prose only |

## 0. One-time setup

Local commits already exist in repo-b, repo-c and the new repo-d. Nothing is
pushed. Review them, then push.

```sh
cd ~/go/src/github.com/martindekov

# repo-b: master and release both have a new commit
git -C repo-b log --oneline -3 master
git -C repo-b log --oneline -3 release
git -C repo-b push origin master release

git -C repo-c push origin master

# repo-d is a new repository (private, topic drover)
cd repo-d
gh repo create martindekov/repo-d --private --source . --push
gh repo edit martindekov/repo-d --add-topic drover
cd ..
```

If you use a fine-grained token (`GITHUB_TOKEN`), add repo-d to it (Contents
and Pull requests read and write). With only the `gh` login nothing is needed.

Make sure the model login works (the agent uses your Bedrock profile):

```sh
aws sso login          # if your session expired
cd ~/go/src/github.com/martindekov/drover
go build -o drover ./cmd/drover
./drover contract check ../repo-b
./drover status --owner martindekov
```

`status` should list four enrolled repositories. repo-a PR 4 may still carry
the `drover` label and show a `flag-ambiguity`; remove the label if so:

```sh
gh pr edit 4 -R martindekov/repo-a --remove-label drover
```

## 1. repo-a -> repo-b (a plain values change)

Make a change in repo-a, a normal PR, merge it:

```sh
cd ~/go/src/github.com/martindekov/repo-a
git checkout -b scale-to-6
sed -i 's/replicas: 5/replicas: 6/' charts/component-a/values.yaml
git commit -asm "Scale component-a to 6 replicas"
git push -u origin scale-to-6
gh pr create --fill && gh pr merge --merge --delete-branch
git checkout master && git pull
SHA=$(git rev-parse HEAD); echo $SHA
```

Rehearse without pushing anything (the agent still runs, so this costs a few
cents; the diffs are printed):

```sh
cd ~/go/src/github.com/martindekov/drover
./drover release martindekov/repo-a@$SHA --owner martindekov --runner claude --dry-run
```

Release for real. It opens two PRs in repo-b (master and release) only after
Drover's own gates pass:

```sh
./drover release martindekov/repo-a@$SHA --owner martindekov --runner claude
```

The base (what changed since the last release) is found from the previous
Drover PRs. If Drover says it is the first release, add `--base <sha>`.

Review and merge both PRs in repo-b. The `release` PR is the one that matters
next: its merge is the event repo-b releases.

## 2. repo-b -> repo-c and repo-d: the same command again

You only ever name your original commit. After merging the two repo-b PRs, run
the same command:

```sh
./drover release martindekov/repo-a@$SHA --owner martindekov --runner claude --dry-run
./drover release martindekov/repo-a@$SHA --owner martindekov --runner claude
```

Drover finds what your merged PRs caused (repo-b's `release` merge is an event
in repo-b's own stream, linked to your chain through the PR marker) and prints
`continues with martindekov/repo-b/component-a at ...`. It then opens one PR in
repo-c (the script does the work) and one in repo-d (the agent edits three
files from prose). Merge them and run it once more: everything shows `noop`.

* Each run takes the next safe step. A hop already open or merged is left alone,
  so rerunning is always safe; rerun after each round of merges until it only
  prints `noop`.
* The downstream hops carry no `--base` diff (the runner gets the snapshot of
  repo-b at its release commit, which these runbooks use). Only the commit you
  name has a range.
* GitHub can take a while to list a just-merged PR (seen: about 20 minutes on
  Day 2). If the `continues with` line is missing, wait and rerun.
* `./drover reconcile --owner martindekov --runner claude` does the same
  for every repository at once, without naming any commit.

## 2b. Ordering the branches of repo-b (optional)

By default repo-b's `master` and `release` PRs open together. To make `release`
wait until `master` is merged, add `sequence` to repo-b's `adopts` entry in
`.github/drover/release.md` (on `master`, and on `release` if it carries its
own copy), push, and release as usual:

```yaml
    adopts:
      - upstream: martindekov/repo-a
        component: component-a
        sequence: [master, release]
```

The first run opens only the `master` PR and prints the `release` hop as
`blocked  (waiting for martindekov/repo-b@master to merge first (sequence))`.
Merge the master PR, run the same `drover release` again, and the `release`
PR opens. Remove the line to go back to both at once.

## 3. Making the agent heal (repo-a changes shape)

Make repo-b's platform expect a renamed key. This is a repo-b commit on both
branches (the schema is a protected path, so the agent cannot "fix" it):

```sh
cd ~/go/src/github.com/martindekov/repo-b
for branch in master release; do
  git checkout $branch && git pull
  echo replicaCount > schemas/component-a.required-keys
  git commit -asm "Platform now requires replicaCount"
done
git push origin master release
git checkout master
```

Release another repo-a change that still uses `replicas` (repeat step 1 with
`replicas: 7`). Drover's gates reject the copied chart (`make validate`), the
agent migrates `values.yaml` to `replicaCount` keeping the value and refreshes
the lock, and only then the PR opens. The PR diff shows `replicas: 4` ->
`replicaCount: 7`, nothing else beyond the version and lock changes.

If you want to see Drover's own gate loop (not the agent's self-check) fail,
run with `--runner scripted`: it copies the chart but runs no `make`, so the
gates fail, nothing is pushed, and the outcome is `failed`.

## 3b. A conflict that Drover heals

With `sequence: [master, release]` the first run opens only the master PR, which
leaves time to make it conflict. After a new repo-a change and
`drover release repo-a@$SHA`, and while the master PR is still open, push a
human change to repo-b master that touches the same place (the line right after
the one the PR changes):

```sh
cd ~/go/src/github.com/martindekov/repo-b
git checkout master && git pull
printf 'logLevel: debug # local: investigating an incident\n' >> charts/component-a/values.yaml
git commit -asm "Raise log level while we investigate" && git push origin master
```

The master PR now conflicts. Wait a minute (GitHub computes mergeability
lazily and may report nothing on the first look), then run the same release
command again:

```sh
./drover release martindekov/repo-a@$SHA --owner martindekov --runner claude
```

Expected: the master hop is a `regenerate-hop` with `attempt=2` ("conflicts with
its base; regenerate and repair, uses an attempt"). Drover rebuilds the branch
from the new tip, the agent redoes the change in a REPAIR run and keeps the
line marked `# local:` (the runbook says to), and the PR is force-pushed and
updated. The PR then shows both the new upstream value and the kept
`logLevel` line, and no conflict. After `max-attempts` failed repairs it is
labelled `drover:needs-human` instead.

If the first rerun still says `PR open and healthy`, GitHub had not computed
the conflict yet; run it again after a minute.

Then merge the master PR, rerun (the release PR opens), merge it, rerun
(repo-c and repo-d).

## 4. Things to check afterwards

* `./drover status --owner martindekov`: what is still pending or open. Merged and closed hops are hidden; `--show merged,closed` brings them back.
* Running the same `drover release` again is safe: the PRs exist, so every hop
  is skipped (`PR already exists`).
* Closing a Drover PR means "no": it is never reopened.
* The agent runs in bubblewrap: it sees `/usr` read-only, an empty home, the
  target checkout read-write and the source checkout read-only. Use
  `--no-sandbox` only to compare.
