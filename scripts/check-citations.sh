#!/usr/bin/env bash
# List the file:line citations in a review report that cannot be right. Used by
# .github/workflows/claude-code-review.yml before a report is posted.
#
#   scripts/check-citations.sh report.md
#
# Files are read from HEAD, because the Claude action swaps .claude/ and CLAUDE.md in the working
# tree. Short names (me.go:45) are matched by the end of the path. Library files are ignored. This
# finds lines that do not exist, not a wrong line that does.
#
# Exit codes: 0 nothing wrong; 1 problems, one Markdown list item each; 2 usage or empty report.
set -euo pipefail

if [ $# -ne 1 ] || [ ! -s "$1" ]; then
  echo "check-citations: usage: $(basename "$0") <report>, which must not be empty" >&2
  exit 2
fi
report=$(cat "$1")
cd "$(git rev-parse --show-toplevel)"
files=$(git ls-tree -r -z --name-only HEAD | tr '\0' '\n')

# matches <path>: the file itself, or else every file whose path ends in /<path>.
matches() {
  if grep -qxF -- "$1" <<<"$files"; then echo "$1"; return; fi
  WANT="/$1" awk '{ w = ENVIRON["WANT"]; d = length($0) - length(w); if (d > 0 && substr($0, d + 1) == w) print }' <<<"$files"
}
# has_folder <path>: true when a file of this repository is under that folder.
has_folder() {
  WANT="$1/" awk 'index($0, ENVIRON["WANT"]) == 1 { found = 1 } END { exit !found }' <<<"$files"
}
# fits <lines> <numbers>: true when every number is a line of the file.
fits() {
  local n
  for n in ${2//[-,]/ }; do
    [ ${#n} -le 9 ] && [ "$((10#$n))" -ge 1 ] && [ "$((10#$n))" -le "$1" ] || return 1
  done
}

code=0
cited=$(grep -oE '[A-Za-z0-9_./@+-]*(\.[A-Za-z][A-Za-z0-9]*|Makefile|Dockerfile):[0-9]+([-,][0-9]+)*' <<<"$report" |
  awk '!seen[$0]++' || true)
while IFS= read -r citation; do
  [ -n "$citation" ] || continue
  path=${citation%:*} numbers=${citation##*:}
  # Absolute paths and URLs, module versions and node_modules are not files of this repository.
  case "$path" in /* | *@* | *node_modules/*) continue ;; esac
  path=${path#./} path=${path#.claude-pr/}
  found=$(matches "$path")
  if [ -z "$found" ]; then
    # A bare name, or a path whose folder is not in this repository, is a library file: Go's own
    # library also has internal/ and cmd/.
    [[ "$path" == */* ]] || continue
    [[ "$path" == .* ]] || has_folder "${path%/*}" || continue
    echo "- \`$path:$numbers\`: no such file in this repository"
    code=1
    continue
  fi
  good="" count=0
  while IFS= read -r file; do
    count=$((count + 1))
    lines=$(git show "HEAD:$file" | awk 'END { print NR }')
    if fits "$lines" "$numbers"; then good=1; break; fi
  done <<<"$found"
  [ -z "$good" ] || continue
  if [ "$count" = 1 ]; then
    echo "- \`$path:$numbers\`: the file has $lines lines"
  else
    echo "- \`$path:$numbers\`: no file with that name has that many lines"
  fi
  code=1
done <<<"$cited"
exit "$code"
