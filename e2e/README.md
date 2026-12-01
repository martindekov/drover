# e2e: mock repositories and black-box tests

Synthetic repositories shaped like DESIGN.md Section 16. Each directory is a
stand-in for a repository checkout: only its `.github/drover/` contract files
exist for now. Do not copy anything from real repositories here.

    repo-a  ->  repo-b (master, release)  ->  repo-c (master)

Try them by hand:

    go run ./cmd/drover contract check e2e/repo-b

Run the tests (they build the real `drover` binary and run it, so they are
black-box; no network and no credentials needed):

    go test ./e2e/...

Add a mock repo as `e2e/<name>/.github/drover/{release,runbook}.md`. Every
directory containing a `.github` folder is validated by `TestMockReposAreValid`,
so a broken fixture fails `go test ./...`.

Tests that talk to real GitHub (synthetic repositories, a token) will live in
this package behind a `//go:build e2e` tag so a plain `go test ./...` stays
offline.
