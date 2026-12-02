# e2e: mock repositories and black-box tests

Synthetic repositories shaped like DESIGN.md Section 16. Each directory is a
stand-in for a repository checkout: only its `.github/drover/` contract files
exist for now. Do not copy anything from real repositories here.

    repo-a  ->  repo-b (master, release)  ->  repo-c (master)

Try them by hand:

    go run ./cmd/drover contract check e2e/repo-b

`fixture.yaml` layers GitHub activity (merged PRs, Drover PRs with markers) on
top of the mock repositories, so commands that read GitHub run offline:

    go run ./cmd/drover status --fixture e2e

`scenarios/*.yaml` are small stories over the same mock repositories. Each one
starts with a comment saying what reconcile should decide:

    go run ./cmd/drover reconcile --fixture e2e --scenario e2e/scenarios/queue.yaml

Scenarios: `fresh-release` (first adoption starts only the newest event),
`queue` and `parallel` (block vs parallel adoption), `behind-base` (mechanical
update, no attempt), `conflict-and-escalate` (repair uses attempts, then a
human), `human-edit` (hands off). A scenario can also override a file with a
`files:` entry, which is how `parallel` changes repo-b's contract.

Run the tests (they build the real `drover` binary and run it, so they are
black-box; no network and no credentials needed):

    go test ./e2e/...

Add a mock repo as `e2e/<name>/.github/drover/{release,runbook}.md`. Every
directory containing a `.github` folder is validated by `TestMockReposAreValid`,
so a broken fixture fails `go test ./...`.

Tests that talk to real GitHub (synthetic repositories, a token) will live in
this package behind a `//go:build e2e` tag so a plain `go test ./...` stays
offline.
