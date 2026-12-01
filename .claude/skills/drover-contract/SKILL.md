---
name: drover-contract
description: Implement internal/contract - parsing release.md and runbook.md frontmatter, consent rule, validation. Drover milestone M1 part 1. No network.
---

# M1a - Contracts (internal/contract)

Goal: pure, table-tested parsing of the two contract files.

## Read first
DESIGN.md Section 2 (contract format, with the example release.md and
runbook.md at about lines 82-165), Section 4 (consent rule, branches, targets),
Section 12 entries on branch mapping, and Section 16.

## Build
* Types: `Release` (components with `paths`, `trigger`, `branches`, `targets`,
  `includes`), `Runbook` (`preconditions`, `gates`, `protected-paths`,
  `wait-for`, `max-attempts`, action allowlist), each with its Markdown body kept
  as a raw string (prose is for the agent, not parsed).
* `Parse(r io.Reader)` splits `---` frontmatter and body; yaml.v3 decoding
  with `KnownFields(true)` so unknown keys are errors.
* Validation: unknown or missing `version` rejected; empty paths; invalid
  trigger; `max-attempts` default 3; protected-paths always include
  `.github/workflows/**`.
* Consent rule function: given source release edge and target runbook, is the
  hop allowed (Section 4). Put it here as a pure function.
* Path matching helper for component `paths` globs (decide `**` semantics and
  document it in a test).

## Tests (write first, table-driven)
Valid files from the Section 2 examples and Section 16 (adapted to repo-a/b/c);
malformed YAML; unknown field; unknown version; missing delimiter; consent
allowed and denied; glob matches.

## Your steps
None. If Section 12 has an open question that changes the format (branch
mapping), choose the simplest option, say so, and log it in Section 13.

## End of session
Update Section 11 status ("M1 contract done"). Next skill: drover-marker.
