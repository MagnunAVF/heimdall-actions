---
name: review-agents
description: Review the project with the reviewer, security and QA agents, on changed content (default), the full repository or one area. Use when asked for a review, a security check or a QA check.
argument-hint: "[all|reviewer|security|qa] [changed|full|backend|frontend|infra|ci|tooling|docs|<path>...]"
---

Review with: $ARGUMENTS

1. Read the arguments. The first may name the agents; the rest is the scope.
   - `reviewer` → `reviewer`; `security` → `security-reviewer`; `qa` → `qa-reviewer`; `all` or no
     agent → all three.
   - No scope → `changed`.
2. Run `scripts/review-scope.sh <scope>`. On exit 3 say there is nothing to review and stop; on any
   other error show its message and stop. For `changed`, run `git fetch origin` first.
3. Start the chosen agents at the same time, one Agent call each. Give each one the scope and, if
   the branch has one, the ENG id. Don't tell them what you expect them to find.
4. Report their findings together: Blocking first, then Should fix, then Nits. Mark each with its
   agent, merge duplicates, and keep every `file:line`. Include QA's proposed tests and everything
   that was not checked.
5. Don't fix anything. Ask which findings to act on.
