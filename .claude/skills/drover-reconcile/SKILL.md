---
name: drover-reconcile
description: Implement internal/reconcile - the pure state machine turning observed state into actions. Drover milestone M3. No network, fake state only.
---

# M3 - Reconcile decisions

## Read first
DESIGN.md Sections 4 (cursor), 4.1 (queue rule with block/parallel; supersession is Section 15, skip),
6 (hop lifecycle), 6.1 (triage verdicts), 8 (statuses), 12.

## Build
* `Reconcile(observed discover.Observed, cfg Config) []Action` - pure, no I/O,
  deterministic ordering of actions.
* Action types: `StartHop`, `RegenerateHop`, `MarkBlocked`, `Escalate`
  (label needs-human), `FlagAmbiguity`, `Noop` with a reason string. PR
  creation itself is executed in internal/hop, not here.
* Rules: start a chain when an event has no marker; next hop only after the
  upstream hop merged and the next repo's own trigger fired; skip edges without
  consent; detect cycles; attempt cap from the marker; blocked consumes no
  attempt; reruns and infra errors do not consume attempts; non-bot commit on
  branch -> do nothing; queue rule: one in-flight chain per source/target
  unless the target adopts with `mode: parallel`. Only repair work (conflicts,
  failed gates) uses an attempt; a PR merely behind its base is updated with
  the same attempt. Events start chains by position (the cursor), not by time.
* Preconditions are evaluated by the hop code, so here `blocked` is an input
  (observed status), not computed.

## Tests (the bulk of the milestone)
Table tests with fake `Observed`: fresh event, already open PR, behind base, conflicts,
cap reached, cycle, blocked, queued second event, human commit, ambiguity.
Include the Section 16 shape.

## Your steps
None.

## End of session
Update Section 11 status ("M3 done"). Next skill: drover-hop-validate.
