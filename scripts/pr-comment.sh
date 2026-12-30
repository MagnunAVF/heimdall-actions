#!/usr/bin/env bash
# Create or update a review agent's single comment on a pull request. Used by
# .github/workflows/claude-code-review.yml, so each push replaces the old report.
#
#   scripts/pr-comment.sh reviewer 33 report.md
#
# A hidden marker on the first line identifies the comment; only comments written by
# github-actions[bot] are ever updated.
#
# Exit codes: 0 posted; 1 empty report or gh failed; 2 usage error. Needs gh (authenticated) and jq.
set -euo pipefail

usage() {
  echo "pr-comment: usage: $(basename "$0") reviewer|security-reviewer|qa-reviewer <pr-number> <file>" >&2
  exit 2
}
[ $# -eq 3 ] || usage
agent=$1 pr=$2 report=$3
case "$agent" in reviewer | security-reviewer | qa-reviewer) ;; *) usage ;; esac
[[ "$pr" =~ ^[0-9]+$ ]] || usage
[ -s "$report" ] || { echo "pr-comment: the report $report is empty or missing" >&2; exit 1; }

marker="<!-- review-agent: $agent -->"
body=$(mktemp)
trap 'rm -f "$body"' EXIT
limit=60000 # GitHub rejects comments over 65536 characters.
{
  echo "$marker"
  head -c "$limit" "$report"
  if [ "$(wc -c <"$report")" -gt "$limit" ]; then
    printf '\n\n_Report cut here; the full text is in the workflow run summary._\n'
  fi
} >"$body"

comments=$(gh api --paginate "repos/{owner}/{repo}/issues/$pr/comments")
id=$(jq -rs --arg m "$marker" \
  '[.[][] | select(.user.login == "github-actions[bot]" and (.body | startswith($m))) | .id] | first // empty' \
  <<<"$comments")
if [ -n "$id" ]; then
  gh api -X PATCH "repos/{owner}/{repo}/issues/comments/$id" -F "body=@$body" --silent
else
  gh api -X POST "repos/{owner}/{repo}/issues/$pr/comments" -F "body=@$body" --silent
fi
