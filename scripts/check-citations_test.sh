#!/usr/bin/env bash
# Tests for scripts/check-citations.sh, in a throwaway git repo.
# Run: bash scripts/check-citations_test.sh
set -u

here=$(cd "$(dirname "$0")" && pwd)
script="$here/check-citations.sh"
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
repo="$tmp/repo"

mkdir -p "$repo/internal/api" "$repo/internal/store" "$repo/.claude"
seq 1 60 >"$repo/internal/api/me.go"
seq 1 10 >"$repo/internal/api/doc.go"
seq 1 40 >"$repo/internal/store/doc.go"
printf '1\n2\n3' >"$repo/no-newline.txt"
seq 1 20 >"$repo/Makefile"
seq 1 30 >"$repo/.claude/rules.md"
git -C "$repo" init -q
git -C "$repo" add . && git -C "$repo" -c user.name=t -c user.email=t@t commit -qm init
# In CI the working tree has dev's shorter .claude/; the commit has the PR's.
seq 1 5 >"$repo/.claude/rules.md"

pass=0 fail=0
# check <name> <want-exit> <want-output> <report text>
check() {
  local name=$1 want_code=$2 want=$3 out code
  printf '%s\n' "$4" >"$tmp/report.md"
  out=$(cd "$repo" && bash "$script" "$tmp/report.md" 2>/dev/null)
  code=$?
  if [ "$code" = "$want_code" ] && [ "$out" = "$want" ]; then pass=$((pass + 1)); else
    fail=$((fail + 1))
    printf 'FAIL %s\n  exit:   got %s want %s\n  output: got %q\n          want %q\n' "$name" "$code" "$want_code" "$out" "$want"
  fi
}

check "valid line"           0 "" '1. `internal/api/me.go:60` Problem.'
check "valid range and list" 0 "" 'See internal/api/me.go:4-9 and `internal/api/me.go:8,24,40`.'
check "line and column"      0 "" 'internal/api/me.go:12:5'
check "last line without a newline" 0 "" 'no-newline.txt:3'
check "file without extension" 0 "" 'Makefile:20'
check "line past the end"    1 '- `internal/api/me.go:61`: the file has 60 lines' 'internal/api/me.go:61'
check "range ends past it"   1 '- `internal/api/me.go:55-70`: the file has 60 lines' 'internal/api/me.go:55-70'
check "one of a list"        1 '- `internal/api/me.go:8,99`: the file has 60 lines' 'internal/api/me.go:8,99'
check "line 0"               1 '- `internal/api/me.go:0`: the file has 60 lines' 'internal/api/me.go:0'
check "absurd number"        1 '- `internal/api/me.go:99999999999999999999`: the file has 60 lines' 'internal/api/me.go:99999999999999999999'
check "Makefile past the end" 1 '- `Makefile:21`: the file has 20 lines' 'Makefile:21'
check "path does not exist"  1 '- `internal/api/nope.go:3`: no such file in this repository' 'internal/api/nope.go:3'
check "review input cited"   1 '- `.review-input/diff.patch:9`: no such file in this repository' '.review-input/diff.patch:9'
check "reported once"        1 '- `internal/api/me.go:61`: the file has 60 lines' 'internal/api/me.go:61 and internal/api/me.go:61'
check "several"              1 '- `internal/api/me.go:61`: the file has 60 lines
- `no-newline.txt:4`: the file has 3 lines' 'internal/api/me.go:61, no-newline.txt:4, internal/api/me.go:1'

check "short name"                    0 "" 'as `me.go:45-50` does'
check "short name past the end"       1 '- `me.go:61`: the file has 60 lines' 'me.go:61'
check "short name, one match is long enough" 0 "" 'doc.go:35'
check "short name, no match is"       1 '- `doc.go:41`: no file with that name has that many lines' 'doc.go:41'
check "partial path"                  0 "" 'api/me.go:45'

check "library file"       0 "" 'Fiber sets it to nil (`ctx.go:959`).'
check "module cache path"  0 "" '/home/runner/go/pkg/mod/github.com/gofiber/fiber/v3@v3.8.0/ctx.go:959 and github.com/gofiber/fiber/v3@v3.8.0/req.go:348'
check "node_modules"       0 "" 'web/node_modules/keycloak-js/lib/keycloak.js:900'
check "standard library path" 0 "" 'net/http/server.go:3012'
check "module path without a version" 0 "" 'golang.org/x/net/http2/frame.go:20'
check "library path under a folder name of ours" 0 "" 'internal/poll/fd_unix.go:55 internal/api.v2/x.go:3 cmd/go/internal/load/pkg.go:100'
check "invented file in a real folder" 1 '- `internal/store/nope.go:3`: no such file in this repository' 'internal/store/nope.go:3'
check "URL, host, image and time" 0 "" 'https://example.com/a/b.go:12 http://localhost.dev:8080/x 127.0.0.1:5432 postgres:17.12-alpine quay.io/keycloak/keycloak:26 at 12:30'

check "the PR version of .claude is used" 0 "" '.claude/rules.md:30'
check "its CI snapshot path too"          0 "" '.claude-pr/.claude/rules.md:30'
check "past the PR version"               1 '- `.claude/rules.md:31`: the file has 30 lines' '.claude/rules.md:31'

check "no citations" 0 "" 'No findings.'
: >"$tmp/empty"
for args in "$tmp/empty" "$tmp/missing" ""; do
  # shellcheck disable=SC2086
  (cd "$repo" && bash "$script" $args) >/dev/null 2>&1
  code=$?
  if [ "$code" = 2 ]; then pass=$((pass + 1)); else fail=$((fail + 1)); echo "FAIL usage \"$args\": exit $code, want 2"; fi
done

echo "check-citations: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
