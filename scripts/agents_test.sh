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

# The same for every other way to write it: only these fields of the event may appear.
event_text() {
  sed -E 's/github\.event\.pull_request\.(number|head\.sha|head\.repo\.full_name)([^A-Za-z0-9_.]|$)/\2/g' "$1" |
    grep -E 'github\.event([^_A-Za-z]|$)|github *\[|toJSON\( *github'
}
refute "the workflow uses other event fields" event_text "$workflow"
sample=$(mktemp)
for text in "github.event.pull_request['title']" "toJSON(github.event.pull_request)" \
  "github['event'].pull_request.body" "github.event.pull_request.title" "toJSON(github)"; do
  echo "x: \${{ $text }}" >"$sample"
  expect "event text is caught: $text" event_text "$sample"
done
rm -f "$sample"

# Run the publish step itself (the last one in the file) with a made-up agent log, without a PR.
# publish <report> [dir]: prints the summary page and leaves the job log in $joblog. dir holds the
# scripts/ to use, this repository by default.
joblog=$(mktemp)
step=$(awk '/name: Publish the report/ { f = 1 } f && r { sub(/^          /, ""); print } f && /run: \|/ { r = 1 }' "$workflow")
publish() {
  local dir
  dir=$(mktemp -d)
  jq -n --arg r "$1" '[{type: "result", subtype: "success", result: $r}]' >"$dir/log.json"
  (cd "${2:-$root}" && AGENT=reviewer PR="" SHA=0123456789 LOG="$dir/log.json" RUNNER_TEMP="$dir" \
    GITHUB_STEP_SUMMARY="$dir/summary.md" bash -e -c "$step" >"$joblog" 2>/dev/null) && cat "$dir/summary.md"
  rm -rf "$dir"
}
good=$(publish 'See `Makefile:1`.')
expect "a report is published" grep -qF 'See `Makefile:1`.' <<<"$good"
refute "a good report has a warning" grep -qF '[!WARNING]' <<<"$good"
wrong=$(publish 'See `Makefile:99999`.')
expect "a wrong citation gets a warning" grep -qF 'not found in this repository' <<<"$wrong"
expect "the report stays under the warning" grep -qF 'See `Makefile:99999`.' <<<"$wrong"
expect "an empty report gets a note" grep -qF 'empty report' <<<"$(publish '')"
broken=$(mktemp -d)
mkdir "$broken/scripts"
printf '#!/usr/bin/env bash\nexit 2\n' >"$broken/scripts/check-citations.sh"
chmod +x "$broken/scripts/check-citations.sh"
unchecked=$(publish 'See `Makefile:1`.' "$broken")
rm -rf "$broken"
expect "a report is published when the citation check fails" grep -qF 'See `Makefile:1`.' <<<"$unchecked"
expect "it says that the citations were not checked" grep -qF 'could not be checked' <<<"$unchecked"
refute "a checked report says that" grep -qF 'could not be checked' <<<"$good"

# The log has the report too, so that gh can read it. Between the stop and resume markers GitHub
# runs no workflow commands.
marker() { sed -n 's/^::stop-commands::\(.*\)$/\1/p' "$joblog" | head -1; }
hostile='## Reviewer review: full
::error::not an error
::add-mask::Makefile'
summary=$(publish "$hostile")
first=$(marker)
between=$(M="$first" awk '$0 == "::stop-commands::" ENVIRON["M"] { f = 1; next } $0 == "::" ENVIRON["M"] "::" { f = 0 } f' "$joblog")
outside=$(M="$first" awk '$0 == "::stop-commands::" ENVIRON["M"] { f = 1 } !f; $0 == "::" ENVIRON["M"] "::" { f = 0 }' "$joblog")
expect "the log has the report" grep -qF '## Reviewer review: full' <<<"$between"
expect "the log has the same text as the summary" test "$between" = "$summary"
expect "workflow commands in a report are plain text" grep -qxF '::add-mask::Makefile' <<<"$between"
refute "report text is outside the markers" grep -qE 'not an error|add-mask' <<<"$outside"
expect "commands work again afterwards" grep -qxF "::$first::" "$joblog"
publish "$hostile" >/dev/null
expect "the marker is long" test "${#first}" -ge 32
refute "the marker repeats" test "$first" = "$(marker)"

chatty=$(publish 'Status: writing the report now.

## Reviewer review: changed

No findings.')
refute "text before the heading is published" grep -qF 'Status:' <<<"$chatty"
expect "the report starts with its heading" test "$(head -1 <<<"$chatty")" = '## Reviewer review: changed'
expect "the rest of the report is kept" grep -qF 'No findings.' <<<"$chatty"
expect "a report without a heading is kept" grep -qF 'Line one' <<<"$(publish 'Line one
Line two')"
rm -f "$joblog"

# Every agent named by the skill or the workflow exists.
for ref in $(grep -ohE '\b([a-z]+-)?reviewer\b' "$skill" "$workflow" 2>/dev/null | sort -u); do
  expect "$ref is named but has no file" test -f "$agents/$ref.md"
done

echo "agents: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
