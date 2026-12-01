---
name: drover-m0-skeleton
description: Implement Drover milestone M0 - Go module, cmd/drover entry point and CI. Use at the start of implementation, before any other drover-* skill.
---

# M0 - Skeleton

Goal (docs/DESIGN.md Section 11): `drover --help` runs in CI.

## Read first
CLAUDE.md, DESIGN.md Sections 1 and 9 only.

## Build
* `go mod init github.com/martindekov/drover`; Go version from `go version`.
* `cmd/drover/main.go`: subcommands `reconcile` and `status` (stubs that print
  "not implemented" and exit 2), global flags `--dry-run`, `--config`.
  Use the stdlib `flag` package; no CLI framework.
* Empty package dirs only when they get a file (add `doc.go`) per Section 9.
* `.github/workflows/ci.yml`: `go vet ./...`, `go test ./...`, `go run ./cmd/drover --help`.
  (This is Drover's own CI, not a Drover PR, so the workflows rule does not apply.)
* `.gitignore` already exists; make sure `.local/` is ignored.

## Tests
One test that runs the command dispatch and checks `--help` output and exit codes.

## Your steps
* Confirm the Go toolchain is installed (`go version`).
* After pushing, check that the CI run is green.

## End of session
Update the Section 11 status line ("M0 done"). Next skill: drover-contract.
