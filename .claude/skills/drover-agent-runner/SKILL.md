---
name: drover-agent-runner
description: Implement the subprocess agent Runner, the self-heal loop on broken YAML, and failure triage with a recorded log fixture. Drover milestone M5.
---

# M5 - Agent runner

## Read first
DESIGN.md Sections 6 (steps 4 and 8), 6.1, 7, 7.1, 10, 14. Do NOT spike gh-aw
for hack week: take option (a) and record the choice in Section 13 and
Section 12 (gh-aw spike deferred, Section 14 claim stays unverified).

## Build
* `internal/agent.SubprocessRunner`: runs a configurable coding-agent CLI
  (command from config, default documented) with cwd = WorkDir, prompt built
  from `Task` (runbook body, release body, upstream diff/notes, feedback),
  scrubbed env (reuse internal/validate), timeout. It edits files only; Drover
  does validation, commit, push. No GitHub token in its env, ever.
* Self-heal: the Go loop in hop feeds gate output back as `Task.Feedback` up to
  the cap (already structured in M4; verify it works with a runner that fails
  first and succeeds second).
* Triage (`Kind: triage`): runner returns a structured verdict (class,
  evidence, action) parsed strictly; unknown class -> escalate. Rerun is the
  only automatic action in Phase 1.
* Treat all repo content as untrusted in the prompt; enforce nothing by
  prompt that code can enforce.

## Tests
Unit: prompt assembly golden file; verdict parsing; fake CLI script as the
subprocess (a shell script in testdata that fixes the file on attempt 2).
Fixture: recorded infra-style failure log -> triage verdict "rerun".

## Your steps
* Install and log in to the agent CLI you want to use (for example Claude
  Code) on the machine that runs the demo; tell me its non-interactive
  invocation so I put it in the default config.
* Introduce the deliberately broken `values.yaml` in the demo repo-a
  and run the demo end to end; confirm the repaired PR.
* Rehearse the demo; list any Section 16 deviations in Section 13.

## End of session
Update Section 11 ("M5 done"). M6 and M7 are stretch goals; add skills for
them only if there is time.
