---
name: drover-hop-validate
description: Implement internal/validate - sandboxed command execution for preconditions and gates, scrubbed environment, protected-path diff check. Needed before drover-hop.
---

# Validation and sandboxing (internal/validate)

## Read first
DESIGN.md Section 10 (security rules), Section 6 steps 3-5, Section 2
(preconditions, gates, protected-paths semantics).

## Build
* `RunCommand(ctx, dir, cmd, opts)`: executes via `sh -c` or argv, with a
  scrubbed environment (allowlist PATH, HOME=temp, LANG, plus `DROVER_*`),
  per-command timeout, combined output capture with a size limit, exit code in
  the result. Never pass `GITHUB_TOKEN` or any credential. Network restriction:
  best effort for now (document it; real isolation e.g. bwrap/unshare is a
  follow-up recorded in Section 12).
* `CheckProtectedPaths(changedFiles, patterns)`: glob match, always includes
  `.github/workflows/**` and secret manifests; returns violating paths.
* `ChangedFiles(dir)`: `git diff --name-status` against base, including
  renames and deletions.

## Tests
Env scrubbing (set a fake token in the test process env, command prints env,
assert absent); timeout kills; output limit; protected path hit via rename and
via delete; non-hit.

## Your steps
None. Note for Section 12 if real sandboxing is deferred.

## End of session
Update Section 11 (note validate done under M4). Next skill: drover-hop.
