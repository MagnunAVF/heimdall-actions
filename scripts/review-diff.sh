#!/usr/bin/env bash
# Print the changes against origin/dev with each file's own line numbers, for the review agents. In
# a plain diff an agent sees the position in the diff and cites that instead.
#
#   === scripts/x.sh (changed)
#      12 | unchanged line
#      13 |+added line
#         |-deleted line, which has no number in the new file
#
# Compares the working tree with the merge base of HEAD and origin/dev (REVIEW_BASE overrides it),
# like scripts/review-scope.sh.
#
# Exit codes: 0 printed; 1 git failed or the base is missing; 2 usage error; 3 nothing changed.
set -euo pipefail

die() { echo "review-diff: $1" >&2; exit "${2:-1}"; }
[ $# -eq 0 ] || die "usage: $(basename "$0") (no arguments)" 2
cd "$(git rev-parse --show-toplevel)" || die "not in a git repository"
base_ref=${REVIEW_BASE:-origin/dev}
git rev-parse -q --verify "$base_ref^{commit}" >/dev/null ||
  die "base $base_ref not found; run: git fetch origin"
base=$(git merge-base "$base_ref" HEAD) || die "no common commit with $base_ref"

changes=$(
  git -c core.quotePath=false -c diff.noprefix=false -c diff.mnemonicPrefix=false \
    diff --no-color --no-ext-diff -M "$base" -- | awk '
    function header() { if (path != "" && !shown) { print "=== " path " (" status ")"; shown = 1 } }
    # Inside a hunk the counts from its @@ line decide, so content never looks like a header.
    old > 0 || new > 0 {
      kind = substr($0, 1, 1); text = substr($0, 2)
      if (kind == "\\") next
      if (kind == "-") { printf "      |-%s\n", text; old--; next }
      printf "%5d |%s%s\n", line++, (kind == "+" ? "+" : " "), text
      new--; if (kind != "+") old--
      next
    }
    /^diff --git / {
      header()
      # Both names are equal unless the file was renamed: "a/<name> b/<name>".
      names = substr($0, 12); path = substr(names, 3, (length(names) - 5) / 2)
      status = "changed"; shown = 0; hunks = 0; next
    }
    /^new file mode / { status = "new file"; next }
    /^deleted file mode / { status = "deleted"; next }
    /^rename from / { status = "renamed from " substr($0, 13); next }
    /^rename to / { path = substr($0, 11); next }
    /^Binary files / { status = "binary"; next }
    /^@@ / {
      header()
      if (hunks++) print "      ..."
      split($2, o, ","); split($3, n, ",")
      old = ($2 ~ /,/) ? o[2] + 0 : 1
      new = ($3 ~ /,/) ? n[2] + 0 : 1
      line = substr(n[1], 2) + 0
    }
    END { header() }'
)
# A trailing slash marks a nested repository, such as a worktree.
untracked=$(git ls-files --others --exclude-standard -z | tr '\0' '\n' |
  sed -e '/\/$/d' -e '/^$/d' -e 's/^\(.*\)$/=== \1 (untracked, read the file)/')

[ -n "$changes$untracked" ] || die "nothing changed against $base_ref" 3
if [ -n "$changes" ]; then printf '%s\n' "$changes"; fi
if [ -n "$untracked" ]; then printf '%s\n' "$untracked"; fi
