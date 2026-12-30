#!/usr/bin/env bash
# Tests for scripts/review-scope.sh. Every case runs in a throwaway git repo with a fake
# origin/dev ref, so nothing touches the network. Run: bash scripts/review-scope_test.sh
set -u

here=$(cd "$(dirname "$0")" && pwd)
script="$here/review-scope.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
repo="$tmp/repo"

g() { git -C "$repo" -c user.name=t -c user.email=t@t "$@"; }
put() { mkdir -p "$repo/$(dirname "$1")" && echo "${2:-x}" >"$repo/$1"; }

# fresh: a branch at origin/dev, where every area has at least one file.
fresh() {
  rm -rf "$repo" && mkdir -p "$repo" && git -C "$repo" init -q -b dev
  local f
  for f in cmd/api/main.go internal/api/a.go internal/apix/b.go internal/store/db/gen.go \
    test/integration/t.go go.mod go.sum sqlc.yaml web/src/App.tsx web/package-lock.json \
    infra/local/docker-compose.yml .github/workflows/ci.yml scripts/x.sh Makefile .golangci.yml \
    .claude/agents/reviewer.md .vscode/extensions.json CLAUDE.md .gitignore docs/p.md README.md LICENSE; do
    put "$f"
  done
  echo "ignored/" >"$repo/.gitignore"
  g add . && g commit -qm base && g update-ref refs/remotes/origin/dev HEAD
  g checkout -qb feat/x
}

pass=0 fail=0
# check <name> <want-exit> <want: files, "deleted:<f>" and "generated:<f>" lines, any order>
#       <want-stderr-substring> -- <args...>
check() {
  local name=$1 want_code=$2 want=$3 want_err=$4
  shift 5
  local out code err section="" line got=""
  out=$(cd "$repo" && bash "$script" "$@" 2>"$tmp/stderr")
  code=$?
  err=$(cat "$tmp/stderr")
  while IFS= read -r line; do
    case "$line" in
      "") ;;
      "# deleted"*) section="deleted:" ;;
      "# generated"*) section="generated:" ;;
      "#"*) section="" ;;
      *) got="$got$section$line"$'\n' ;;
    esac
  done <<<"$out"
  got=$(printf '%s' "$got" | LC_ALL=C sort)
  want=$(printf '%s' "$want" | LC_ALL=C sort)
  if [ "$code" = "$want_code" ] && [ "$got" = "$want" ] &&
    { [ -z "$want_err" ] || [[ "$err" == *"$want_err"* ]]; }; then
    pass=$((pass + 1))
  else
    fail=$((fail + 1))
    printf 'FAIL %s\n  exit:   got %s want %s\n  files:  got %q\n          want %q\n  stderr: got %q want *%s*\n' \
      "$name" "$code" "$want_code" "$got" "$want" "$err" "$want_err"
  fi
}

# Changed content.
fresh
check "nothing changed" 3 "" "nothing to review" --
put internal/api/committed.go && g add . && g commit -qm c
put internal/api/staged.go && g add .
put internal/api/a.go changed
put web/src/new.tsx
put ignored/skip.txt
all='internal/api/a.go
internal/api/committed.go
internal/api/staged.go
web/src/new.tsx'
check "no arguments"               0 "$all" "" --
check "changed"                    0 "$all" "" -- changed
check "changed, narrowed to area"  0 "web/src/new.tsx" "" -- changed frontend
check "changed, narrowed to path"  0 "internal/api/staged.go" "" -- changed internal/api/staged.go
check "changed, area untouched"    3 "" "nothing to review" -- changed infra
put internal/api/committed.go again
check "committed and edited again" 0 "$all" "" --

fresh
g rm -q cmd/api/main.go && g mv internal/api/a.go internal/api/renamed.go && g commit -qm c
rm "$repo/README.md"
check "deleted and renamed" 0 "deleted:README.md
deleted:cmd/api/main.go
deleted:internal/api/a.go
internal/api/renamed.go" "" --
check "deleted path as scope" 0 "deleted:cmd/api/main.go" "" -- changed cmd/api/main.go

fresh
put internal/api/a.go mine && g commit -qam mine
g checkout -q dev && put internal/apix/b.go theirs && g commit -qam theirs
g update-ref refs/remotes/origin/dev HEAD && g checkout -q feat/x
check "dev moved ahead" 0 "internal/api/a.go" "" --

fresh
put go.sum new && put internal/store/db/gen.go new && put web/package-lock.json new && put go.mod new
check "generated files listed apart" 0 "generated:go.sum
generated:internal/store/db/gen.go
generated:web/package-lock.json
go.mod" "" --

fresh
put "docs/with space.md" && put "docs/ação.md"
check "spaces and non-ASCII names" 0 "docs/ação.md
docs/with space.md" "" --

fresh
mkdir -p "$repo/.claude/worktrees" && g worktree add -q "$repo/.claude/worktrees/other" -b other
put docs/p.md new
check "nested worktree ignored" 0 "docs/p.md" "" --

# Full repository and areas: tracked files only.
fresh
put internal/untracked.go
backend='cmd/api/main.go
generated:go.sum
generated:internal/store/db/gen.go
go.mod
internal/api/a.go
internal/apix/b.go
sqlc.yaml
test/integration/t.go'
frontend='generated:web/package-lock.json
web/src/App.tsx'
infra='infra/local/docker-compose.yml'
ci='.github/workflows/ci.yml
.golangci.yml
Makefile
scripts/x.sh'
tooling='.claude/agents/reviewer.md
.gitignore
.vscode/extensions.json
CLAUDE.md'
docs='README.md
docs/p.md'
everything="$backend
$frontend
$infra
$ci
$tooling
$docs
LICENSE"
check "full"      0 "$everything" "" -- full
check "repo root" 0 "$everything" "" -- .
check "backend"   0 "$backend"  "" -- backend
check "frontend"  0 "$frontend" "" -- frontend
check "infra"     0 "$infra"    "" -- infra
check "ci"        0 "$ci"       "" -- ci
check "tooling"   0 "$tooling"  "" -- tooling
check "docs"      0 "$docs"     "" -- docs
check "two areas" 0 "$infra
$docs" "" -- infra docs
check "area and path" 0 "$infra
internal/api/a.go" "" -- infra internal/api
check "directory is not a prefix match" 0 "internal/api/a.go" "" -- internal/api
check "./ and trailing slash"  0 "internal/api/a.go" "" -- ./internal/api/
check "absolute path in repo"  0 "internal/api/a.go" "" -- "$repo/internal/api"
check "file"                   0 "cmd/api/main.go" "" -- cmd/api/main.go

# Errors.
check "unknown scope"          2 "" "backend" -- nonsense
check "path outside the repo"  2 "" "outside" -- ../elsewhere
check "absolute path outside"  2 "" "outside" -- /etc/passwd
check "changed and full"       2 "" "changed" -- changed full
check "empty argument"         2 "" "unknown scope" -- ""
g update-ref -d refs/remotes/origin/dev
check "base branch missing"    1 "" "origin/dev" -- changed
check "area needs no base"     0 "$infra" "" -- infra
REVIEW_BASE=dev \
  check "REVIEW_BASE override" 0 "internal/untracked.go" "" -- changed

echo "review-scope: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
