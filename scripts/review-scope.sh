#!/usr/bin/env bash
# Print the files a review agent should look at. Every agent in .claude/agents calls this first.
#
#   scripts/review-scope.sh                    # changed content (default, used in CI)
#   scripts/review-scope.sh changed backend    # changed content, one area only
#   scripts/review-scope.sh full               # every tracked file
#   scripts/review-scope.sh frontend infra     # areas; paths work too (internal/api)
#
# "changed" compares the working tree with the merge base of HEAD and origin/dev (set REVIEW_BASE
# to use another ref) and includes untracked files. Output is one path per line in up to three
# sections: "# files", "# deleted" and "# generated" (sqlc output and lockfiles).
#
# Exit codes: 0 files printed; 1 git failed or the base is missing; 2 usage error;
# 3 nothing to review.
set -euo pipefail

die() { echo "review-scope: $1" >&2; exit "${2:-1}"; }
areas="backend, frontend, infra, ci, tooling, docs"

root=$(git rev-parse --show-toplevel) || die "not in a git repository"
cd "$root"
base_ref=${REVIEW_BASE:-origin/dev}

area_paths() {
  case "$1" in
    backend) printf '%s\n' cmd internal test go.mod go.sum sqlc.yaml ;;
    frontend) echo web ;;
    infra) echo infra ;;
    ci) printf '%s\n' .github scripts Makefile .golangci.yml ;;
    tooling) printf '%s\n' .claude .vscode CLAUDE.md .gitignore ;;
    docs) printf '%s\n' docs README.md ;;
    *) return 1 ;;
  esac
}

# path_scope <arg>: the argument as a path relative to the root, or a usage error.
path_scope() {
  local p=$1
  p=${p#"$root"/} p=${p#./} p=${p%/}
  case "/$p/" in
    //*/ | */../*) die "$1 is outside the repository" 2 ;;
  esac
  if [ -z "$p" ] || { [ ! -e "$p" ] && ! git cat-file -e "HEAD:$p" 2>/dev/null &&
    ! git cat-file -e "$base_ref:$p" 2>/dev/null; }; then
    die "unknown scope \"$1\": use changed, full, an area ($areas) or a path" 2
  fi
  printf '%s\n' "$p"
}

changed="" full="" paths=""
[ $# -eq 0 ] && changed=1
for arg in "$@"; do
  case "$arg" in
    changed) changed=1 ;;
    full | .) full=1 ;;
    *)
      found=$(area_paths "$arg") || found=$(path_scope "$arg") || exit $?
      paths="$paths$found"$'\n'
      ;;
  esac
done
[ -n "$changed" ] && [ -n "$full" ] && die "use either changed or full, not both" 2
[ -n "$full" ] && paths=""

# in_scope: keeps the stdin lines that are one of $paths or inside it (all when it is empty).
in_scope() {
  SCOPE_PATHS=$paths awk '
    BEGIN { n = split(ENVIRON["SCOPE_PATHS"], p, "\n") }
    ENVIRON["SCOPE_PATHS"] == "" { print; next }
    { for (i = 1; i <= n; i++) if (p[i] != "" && ($0 == p[i] || index($0, p[i] "/") == 1)) { print; next } }'
}
lines() { tr '\0' '\n'; }

deleted=""
if [ -n "$changed" ]; then
  git rev-parse -q --verify "$base_ref^{commit}" >/dev/null ||
    die "base $base_ref not found; run: git fetch origin"
  base=$(git merge-base "$base_ref" HEAD) || die "no common commit with $base_ref"
  # A trailing slash marks a nested repository, such as a worktree. It is not part of this one.
  files=$({
    git diff --name-only -z --no-renames --diff-filter=d "$base" -- | lines
    git ls-files --others --exclude-standard -z | lines | sed '/\/$/d'
  } | LC_ALL=C sort -u | in_scope)
  deleted=$(git diff --name-only -z --no-renames --diff-filter=D "$base" -- | lines | in_scope)
else
  files=$(git ls-files -z | lines | in_scope)
fi

generated_re='^internal/store/db/|(^|/)(go\.sum|package-lock\.json)$'
generated=$(grep -E "$generated_re" <<<"$files" || true)
files=$(grep -vE "$generated_re" <<<"$files" || true)

if [ -z "$files$generated$deleted" ]; then
  echo "review-scope: nothing to review in: ${*:-changed}" >&2
  exit 3
fi
section() { if [ -n "$2" ]; then printf '# %s\n%s\n' "$1" "$2"; fi; }
section "files" "$files"
section "deleted" "$deleted"
section "generated (do not review line by line)" "$generated"
