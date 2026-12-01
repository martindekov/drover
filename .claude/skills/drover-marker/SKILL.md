---
name: drover-marker
description: Implement internal/marker - PR marker encode/decode and deterministic chain ID. Drover milestone M1 part 2. No network.
---

# M1b - Markers and chain ID (internal/marker)

## Read first
DESIGN.md Section 3 (chain identity and PR marker), Section 4 (provenance,
`includes`, origin sha), Section 8 (statuses).

## Build
* `ChainID(...)` deterministic from the origin identity defined in Section 3;
  same inputs always give the same output; stable, short, ASCII, safe in
  branch names (`drover/<chain>/<target-branch>`).
* `Marker` struct: chain, hop source, origin sha, target branch, attempt,
  includes. `Encode() string` yields the HTML comment; `Decode(body string)`
  finds exactly one marker in a PR body, returns a typed error for none,
  several, malformed, or unknown version.
* Round-trip and tolerance: marker survives surrounding text and CRLF.
* Branch name helper `BranchName(chain, targetBranch)` including escaping of
  `/` in target branches.

## Tests
Round trip; golden string for the encoded form; malformed; duplicate markers;
chain ID stable across runs (golden values); different origins differ.

## Your steps
None.

## End of session
Update Section 11 status ("M1 done"). Next skill: drover-github-discovery.
