---
name: drover-m0-skeleton
description: Implement Drover milestone M0 - Go module, cmd/drover entry point (cobra command tree) and CI. Use at the start of implementation, before any other drover-* skill.
---

# M0 - Skeleton

Goal (docs/DESIGN.md Section 11): `drover --help` runs in CI.

## Read first
CLAUDE.md, DESIGN.md Sections 1 and 9 only.

## Build
* `go mod init github.com/martindekov/drover`; Go version from `go version`.
* `cmd/drover/main.go`: a `github.com/spf13/cobra` command tree. Subcommands
  `reconcile` and `status` (stubs that print "not implemented" and exit 2),
  persistent flags `--dry-run` and `--config` (valid before or after the
  command). Keep `run(args, stdout, stderr) int` as the testable entry point:
  build a fresh root command per call, `SilenceUsage`/`SilenceErrors`, and map
  errors to exit codes (0 ok, 1 command failure, 2 usage error or stub) with a
  small `exitError` type. One file per command (`contract.go`, later
  `reconcile.go`, `status.go`); `main.go` only wires them.
* Empty package dirs only when they get a file (add `doc.go`) per Section 9.
* `.github/workflows/ci.yml`: `go vet ./...`, `go test ./...`, `go run ./cmd/drover --help`.
  (This is Drover's own CI, not a Drover PR, so the workflows rule does not apply.)
* `.gitignore` already exists; make sure `.local/` is ignored.

## Tests
One test that runs `run(...)` and checks `--help` output, flags before and after
the command, unknown commands and flags, and exit codes.

## Your steps
* Confirm the Go toolchain is installed (`go version`).
* After pushing, check that the CI run is green.

## End of session
Update the Section 11 status line ("M0 done"). Next skill: drover-contract.
