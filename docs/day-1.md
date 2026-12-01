# Hack week, Day 1: what was done and decided

Handoff notes so a new session can start Day 2 from files alone. Read after
README.md and docs/DESIGN.md. DESIGN.md Section 13 holds the same decisions in
its decisions log; this file adds the reasoning, the working preferences and
the Day 2 plan.

## Status

* Day 1 skills run in order: `drover-m0-skeleton`, `drover-contract`,
  `drover-marker`. All done, tested, merged.
* PR #4 "Add Drover CLI skeleton, contract parsing and PR markers" (branch
  `day-1`) and PR #5 "Add e2e folder with mock repos and tests" (branch
  `e2e-init`) are merged to `master`. CI (`go vet`, `go test`,
  `go run ./cmd/drover --help`) was green on both PRs and on `master`.
* DESIGN.md Section 11 status line: "M0 done (CI green), M1 done".
* Nothing exists yet that talks to GitHub. `drover reconcile` and
  `drover status` are stubs (exit 2, "not implemented").
* Default branch on GitHub is `main`; local work happens on `master`
  (origin/HEAD points to `main`). Check before opening a PR.

## What exists

```
cmd/drover/main.go          cobra root, run(args, stdout, stderr) int, exitError
cmd/drover/contract.go      `drover contract check <repo-dir>`
internal/contract/
  contract.go               Split (frontmatter), strict YAML decode, shared checks
  release.go                Release, Component, Target, Adopt, ParseRelease,
                            Validate, Component helpers, Edge + Consent
  runbook.go                Runbook, ParseRunbook, Validate, defaults
internal/marker/marker.go   ChainID, Marker, Encode/Decode, BranchName/ParseBranchName
e2e/                        mock repos repo-a/b/c (Section 16 shape) + black-box tests
.github/workflows/ci.yml    vet, test, --help on push and pull_request
```

Build and try:

    go build -o drover ./cmd/drover        (binary is git-ignored)
    ./drover contract check e2e/repo-b
    go test -count=1 ./...

## Decisions made (and why)

Logged in DESIGN.md Section 13 ("M1 contract and marker choices"). Summary:

* **CLI uses cobra** (the M0 skill said stdlib `flag`; skill and design updated).
  Reason: nested commands, per-command flags, flags in any position, generated
  help. Exit codes: 0 ok, 1 command failure, 2 usage error or not implemented.
  `run(args, stdout, stderr) int` builds a fresh root command per call and is
  the testable entry point. One file per command in `cmd/drover/`.
* **Unknown frontmatter keys are parse errors** (`KnownFields(true)`), stricter
  than Section 3's "additive fields" rule, which is implemented for markers
  only (unknown marker fields are tolerated and listed in `Marker.Unknown`).
* **No source-to-target branch mapping:** every event on a listed source branch
  yields a PR on every branch the target entry lists. Settles the Section 12
  branch-mapping question for now.
* **`paths`, `trigger`, `branches` are required only for a component with
  `targets`.** An adopt-only (terminal) component may omit them.
* **`Consent(srcRepo, srcRelease, srcComponent, dstRepo, dstRelease) Edge`**
  takes both `release.md` files, because `adopts` lives in the target's
  `release.md`, not its runbook. `Edge.Reason` explains a denial (for the
  broken-edge report).
* **Globs use `github.com/bmatcuk/doublestar/v4`**, not custom code. `dir/**`
  also matches `dir` itself (harmless for file paths). Patterns are validated at
  parse time. The protected-paths check (hop-validate milestone) must use the
  same library.
* **Chain ID** = first 12 hex of sha256 of `<repo>@<sha>#<component>` (same idea
  as Docker short IDs). Marker gained an optional `component` field (additive)
  for the Section 4.1 queue rule. Branch names use `url.PathEscape` on the
  target branch: `drover/<chain>/<escaped-target>`.
* **Runbook frontmatter has `allow-actions`** (Section 7.1 allowlist): parsed,
  unused so far. `.github/workflows/**` is always added to `protected-paths`.
* **`drover contract check`** was added (not in the plan): missing file is a
  note, at least one must exist.
* **e2e tests are black-box:** `e2e/e2e_test.go` builds the binary in `TestMain`
  and runs it. Local tier is always on and runs under plain `go test ./...`, so
  CI needs no extra step. A GitHub-facing tier is planned behind `-tags e2e`.
* **Hack-week deviations still in force** (Section 13): a PAT or `gh` token
  replaces GitHub App auth; the agent runner is a subprocess CLI, no gh-aw
  spike. App registration is Phase 1.0, after the demo.

## Working preferences (from this session)

* **Map files to concepts.** Code specific to a type stays in that type's file
  (no `helpers.go` for type-specific code; "helpers" means generic and not
  owned by one object). More files are fine if readability improves.
* **Reuse, do not reinvent.** Prefer a well-known library or the standard
  library (doublestar, url.PathEscape, cobra) over custom code. Check for one
  before writing a parser or encoder. Keep a hand-written piece only when a
  library would not remove code (for example `Split` for frontmatter:
  `adrg/frontmatter` is non-strict, uses yaml.v2, and would need custom wiring).
* **Separate PRs for separable work** (skeleton vs e2e were separate). Do not
  commit or push unless asked. Commit messages: imperative upper-case summary,
  broad-picture bullets (concepts, not files), `git commit -s`.
* Ask-style questions ("is that the case?", "why X?") get answers, not edits.
* ASCII only in repository files. Generic names (`repo-a`, `org/repo-b`).
  Nothing from `.local/` (private real checkouts) goes into the repo or tests.

## Day 2 plan

Skills, in order: `drover-github-discovery` (M2), then `drover-reconcile` (M3).
Result per DESIGN.md Section 11: `drover status` against fixtures.

Things to settle or watch:

* GitHub access sits behind a small interface (fakeable); reconcile must be
  testable with no network. Token from a PAT or `gh auth token`; the agent never
  sees it; never log it.
* Reconcile needs from the existing code: `contract.ParseRelease`/`ParseRunbook`,
  `Consent` (broken edges), `Component.MatchesPath/MatchesBranch` (is a merge an
  event), `marker.ChainID`, `marker.Decode` (typed errors: none, multiple,
  malformed, unknown version -> flag ambiguity, do not guess),
  `marker.BranchName/ParseBranchName` (recover a pushed branch with no PR).
* Section 4.1 Phase 1 queue rule: a hop is `blocked` while an earlier Drover PR
  from the same source component is open against the same target repo and
  branch. `blocked` on a failing precondition consumes no attempt.
* Cobra: `reconcile` and `status` get real flags now (for example repo filter,
  output format). They are separate files `reconcile.go`, `status.go`.
* Tests: use the `e2e/` mock repos as fixtures where it helps; add a fake GitHub
  that serves them. Real-GitHub e2e (synthetic repos, token) is Day 4 and goes
  behind `-tags e2e`, in its own CI job that does not run on fork PRs and uses a
  fine-grained token scoped to the synthetic repos only.

## Open items and loose ends

* **Cross-repo consent check:** `drover contract check` validates one repo. A
  multi-directory mode that runs `Consent` over all of `e2e/` and reports broken
  edges was offered, not built.
* **Skill files for contract and marker** still describe the original wording
  (for example "consent rule uses the target runbook"). Harmless now; update if
  they are reused.
* **No linter in CI** (only `go vet`). Optional: add `gofmt -l` check and a
  `concurrency` group.
* **Section 12 / 14 items** that matter soon: how the first adoption is diffed
  (Section 12), DCO sign-off identity (Section 12). `gh-aw` claims (Section 14)
  stay unverified and are not needed for hack week.
* Naming collision with another project called `drover` (Section 14) is
  unresolved.
