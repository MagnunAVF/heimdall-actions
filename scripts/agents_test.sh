#!/usr/bin/env bash
# Checks the review agents in .claude/agents and everything that names them. How well an agent
# reviews cannot be unit tested; this only keeps the files consistent.
# Run: bash scripts/agents_test.sh
set -u

root=$(cd "$(dirname "$0")/.." && pwd)
agents="$root/.claude/agents"
skill="$root/.claude/skills/review-agents/SKILL.md"
workflow="$root/.github/workflows/claude-code-review.yml"

pass=0 fail=0
# expect <description> <command...>: passes when the command succeeds.
expect() {
  local what=$1
  shift
  if "$@" >/dev/null 2>&1; then pass=$((pass + 1)); else fail=$((fail + 1)); echo "FAIL $what"; fi
}
refute() {
  local what=$1
  shift
  if "$@" >/dev/null 2>&1; then fail=$((fail + 1)); echo "FAIL $what"; else pass=$((pass + 1)); fi
}
# field <file> <key>: one frontmatter value.
field() { awk -v k="$2:" 'NR > 1 && /^---$/ { exit } index($0, k) == 1 { sub(/^[^:]*: */, ""); print }' "$1"; }

for name in reviewer security-reviewer qa-reviewer; do
  expect "$name exists" test -f "$agents/$name.md"
  expect "the skill names $name" grep -qw -- "$name" "$skill"
done

for file in "$agents"/*.md; do
  name=$(basename "$file" .md)
  expect "$name: starts with frontmatter" test "$(head -1 "$file")" = "---"
  expect "$name: name matches the file" test "$(field "$file" name)" = "$name"
  expect "$name: has a description" test -n "$(field "$file" description)"
  # Without a tools line an agent gets every tool, including Edit and Write.
  expect "$name: lists its tools" test -n "$(field "$file" tools)"
  refute "$name: must not edit files" grep -qwE 'Edit|Write|NotebookEdit' <<<"$(field "$file" tools)"
  expect "$name: follows the shared rules" grep -qF ".claude/review-rules.md" "$file"
done

expect "the shared rules resolve the scope" grep -qF "scripts/review-scope.sh" "$root/.claude/review-rules.md"

# CI: all three agents run, they can only read, and no hook runs code from the pull request.
for name in reviewer security-reviewer qa-reviewer; do
  expect "the workflow runs $name" grep -q "\"$name\"" "$workflow"
done
expect "CI agents get read-only tools" grep -qF -- '--tools "Read,Grep,Glob"' "$workflow"
expect "CI agents run without hooks" grep -qF '"disableAllHooks": true' "$workflow"
expect "CI skips forks" grep -qF 'head.repo.full_name == github.repository' "$workflow"

# Each agent is told about every input file, and the diff has real line numbers.
prompt=$(sed -n '/prompt: |/,/claude_args:/p' "$workflow")
for input in scope.txt diff.txt security-scan.md pr.md; do
  expect "the prompt names $input" grep -qF ".review-input/$input" <<<"$prompt"
  expect "the rules explain $input" grep -qF ".review-input/$input" "$root/.claude/review-rules.md"
done
expect "CI uses the numbered diff" grep -qF 'scripts/review-diff.sh' "$workflow"
expect "the rules use the numbered diff" grep -qF 'scripts/review-diff.sh' "$root/.claude/review-rules.md"
expect "citations are checked before posting" test \
  "$(grep -n 'scripts/check-citations.sh' "$workflow" | head -1 | cut -d: -f1)" -lt \
  "$(grep -n 'scripts/pr-comment.sh' "$workflow" | head -1 | cut -d: -f1)"
# As an expression, PR text would be pasted into a shell script or the prompt.
refute "PR title or body used as an expression" grep -qE 'pull_request\.(title|body)' "$workflow"

# Every agent named by the skill or the workflow exists.
for ref in $(grep -ohE '\b([a-z]+-)?reviewer\b' "$skill" "$workflow" 2>/dev/null | sort -u); do
  expect "$ref is named but has no file" test -f "$agents/$ref.md"
done

echo "agents: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
