# Drover - working notes for agents

Drover is a stateless release-propagation CLI (Go) that acts through a GitHub
App. Read these before changing anything, in order:

1. README.md - what Drover is and why (public-facing).
2. docs/DESIGN.md - how: concrete decisions, Go layout, milestones (Section
   11), open questions (Section 12), decisions log (Section 13), unverified
   claims (Section 14).

## Starting a session

1. Read the two files above.
2. Check Section 11 for the milestone status line and pick the next milestone
   (or the one the user names). Work on one milestone per session.
3. Check `git status` and `git log` so you know what is committed.
4. If the task touches an item in Section 12 or 14, say so and resolve or
   verify it before building on top of it. In particular, do not assume the
   `gh-aw` capabilities described in the docs are real; verify them first.

## Conventions

* Language: Go. Shell out to git, helm and kubeconform; do not embed them.
* Use only ASCII characters in files (write `->`, not arrows or box-drawing
  characters), so everything is typeable on a normal keyboard.
* Drover is stateless: state lives in GitHub (PR markers, labels, tracking
  issues). Do not introduce a database or local state file.
* Prose first: repo-specific procedure and recovery belong in runbook prose
  for the agent, not in new manifest fields. Add a frontmatter field only if
  code must decide it cheaply without a model, or it is a guardrail (see
  docs/DESIGN.md Section 2).
* Anything enforceable in code (protected paths, patch-only, validation) must
  be enforced in code, not in prompts. The agent never gets a GitHub token.
* Use generic example names (`repo-a`, `repo-b`, `repo-c`), not real product
  names. Never put real repository names, PR numbers, commit hashes or
  content copied from real repositories into files here, and do not use real
  repositories (or forks) in tests; use synthetic fixture repositories. Real
  checkouts under `.local/` are private reference only and are not part of
  the project.
* Write tests with each milestone. Keep GitHub access behind a small
  interface so reconcile logic is testable without network access.
* Do not commit or push unless the user asks. Commit messages follow the
  repository style: imperative upper-case summary without a trailing period,
  a short bullet body, `Signed-off-by` (use `git commit -s`).

## Ending a session

Before finishing, make sure the next session can pick up from the files alone:

* Update the milestone status line in docs/DESIGN.md Section 11.
* If you made or changed a design decision, update docs/DESIGN.md in the same
  change (Section 13 for the decision and its reason, or the relevant section).
* Move resolved items out of Section 12; add new open questions to it.
* If you verified or disproved something in Section 14, update it.
* Tell the user what changed and what the next milestone is.
