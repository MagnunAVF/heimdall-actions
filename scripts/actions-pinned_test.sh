#!/usr/bin/env bash
# Checks that every action in .github/workflows is pinned to a full commit SHA with the version in
# a comment ("uses: owner/repo@<40 hex> # vX.Y.Z"). Local actions (./path) need no pin. The
# detector is first checked against fixtures, then run on the real workflows. Tool versions (Go,
# Node.js) must not float either.
# Run: bash scripts/actions-pinned_test.sh
set -u

here=$(cd "$(dirname "$0")" && pwd)
workflows="$here/../.github/workflows"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# unpinned <dir>: prints file:line:text for every remote `uses:` that is not pinned.
unpinned() {
  grep -HnE '^[[:space:]-]*uses:' "$1"/*.yml "$1"/*.yaml 2>/dev/null |
    grep -vE 'uses:[[:space:]]+\./' |
    grep -vE 'uses:[[:space:]]+[^@[:space:]]+@[0-9a-f]{40}[[:space:]]+#[[:space:]]*v[0-9]'
}

pass=0 fail=0
# fixture <name> <want: pinned|unpinned> <uses line>
fixture() {
  local name=$1 want=$2 line=$3 got=pinned
  mkdir -p "$tmp/$name"
  printf 'jobs:\n  x:\n    steps:\n%s\n' "$line" >"$tmp/$name/w.yml"
  [ -n "$(unpinned "$tmp/$name")" ] && got=unpinned
  if [ "$got" = "$want" ]; then pass=$((pass + 1)); else
    fail=$((fail + 1)); echo "FAIL fixture $name: got $got want $want ($line)"
  fi
}

sha=11d5960a326750d5838078e36cf38b85af677262
fixture sha-and-version  pinned   "      - uses: actions/checkout@$sha # v4.4.0"
fixture subpath          pinned   "      - uses: github/codeql-action/init@$sha # v3.29.0"
fixture local-action     pinned   "      - uses: ./.github/actions/setup"
fixture reusable-wf      pinned   "    uses: o/r/.github/workflows/x.yml@$sha # v1"
fixture tag              unpinned "      - uses: actions/checkout@v4"
fixture branch           unpinned "      - uses: actions/checkout@main"
fixture short-sha        unpinned "      - uses: actions/checkout@11d5960 # v4.4.0"
fixture no-comment       unpinned "      - uses: actions/checkout@$sha"
fixture comment-no-ver   unpinned "      - uses: actions/checkout@$sha # pinned"
fixture no-ref           unpinned "      - uses: actions/checkout"
fixture docker           unpinned "      - uses: docker://alpine:3"

if ls "$workflows"/*.yml >/dev/null 2>&1; then pass=$((pass + 1)); else
  fail=$((fail + 1)); echo "FAIL no workflows found in $workflows"
fi
if bad=$(unpinned "$workflows"); [ -z "$bad" ]; then pass=$((pass + 1)); else
  fail=$((fail + 1)); printf 'FAIL unpinned actions:\n%s\n' "$bad"
fi

# floating <dir>: prints every Go or Node.js version that is not exact (X.Y.Z), such as stable, lts/*
# or 26, because those change by themselves.
floating() {
  grep -HnE '(go|node)-version:' "$1"/*.yml "$1"/*.yaml 2>/dev/null |
    grep -vE "(go|node)-version:[[:space:]]*(['\"]?)[0-9]+\.[0-9]+\.[0-9]+\2[[:space:]]*([},#]|\$)"
}
# version <name> <want: fixed|floating> <line>
version() {
  local name=$1 want=$2 line=$3 got=fixed
  mkdir -p "$tmp/$name"
  printf '%s\n' "$line" >"$tmp/$name/w.yml"
  [ -n "$(floating "$tmp/$name")" ] && got=floating
  if [ "$got" = "$want" ]; then pass=$((pass + 1)); else
    fail=$((fail + 1)); echo "FAIL version $name: got $got want $want ($line)"
  fi
}
version go-stable     floating '        with: { go-version: stable }'
version node-lts      floating '          node-version: lts/*'
version node-codename floating "          node-version: 'lts/krypton'"
version node-latest   floating '        with: { node-version: "latest" }'
version node-major    floating '          node-version: 26'
version node-wildcard floating "          node-version: '26.x'"
version go-wildcard   floating '        with: { go-version: 1.x }'
version go-minor      floating '          go-version: "1.25"'
version node-range    floating '          node-version: ">=26.15.1"'
version exact-quoted  fixed    "        with: { node-version: '26.15.1' }"
version other-tool    fixed    '          version: v2.14.0'
version exact         fixed    '          node-version: 26.15.1'
version from-file     fixed    '          go-version-file: go.mod'
if bad=$(floating "$workflows"); [ -z "$bad" ]; then pass=$((pass + 1)); else
  fail=$((fail + 1)); printf 'FAIL floating tool versions:\n%s\n' "$bad"
fi

# missing_files <workflows> <root>: prints every version file a workflow names that does not exist.
missing_files() {
  local file
  sed -nE "s/.*(go|node)-version-file:[[:space:]]*['\"]?([^'\"[:space:]},]+).*/\2/p" "$1"/*.yml | sort -u |
    while IFS= read -r file; do [ -f "$2/$file" ] || echo "$file"; done
}
# node_ok <version file> <package.json>: the version is exact and meets the minimum in engines.node.
node_ok() {
  local node minimum
  node=$(cat "$1" 2>/dev/null)
  minimum=$(jq -er '.engines.node | ltrimstr(">=")' "$2") || return 1
  [[ "$node" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] &&
    [ "$(printf '%s\n' "$minimum" "$node" | sort -V | head -1)" = "$minimum" ]
}
# is <name> <want: yes|no> <command...>
is() {
  local name=$1 want=$2 got=no
  shift 2
  "$@" >/dev/null 2>&1 && got=yes
  if [ "$got" = "$want" ]; then pass=$((pass + 1)); else fail=$((fail + 1)); echo "FAIL $name: got $got want $want"; fi
}

root="$here/.."
mkdir -p "$tmp/files" "$tmp/root/web"
echo 26.15.1 >"$tmp/root/web/.node-version"
printf '%s\n' '        with: { node-version-file: web/.node-version }' >"$tmp/files/w.yml"
is "an existing version file is missing" no test -n "$(missing_files "$tmp/files" "$tmp/root")"
printf '%s\n' '          node-version-file: web/.nope' >>"$tmp/files/w.yml"
is "a missing version file is found" yes test "$(missing_files "$tmp/files" "$tmp/root")" = web/.nope
is "a version file of the real workflows is missing" no test -n "$(missing_files "$workflows" "$root")"

pkg="$tmp/package.json"
echo '{"engines":{"node":">=22.12"}}' >"$pkg"
is "a newer Node.js is accepted" yes node_ok "$tmp/root/web/.node-version" "$pkg"
echo '{"engines":{"node":">=27.1"}}' >"$pkg"
is "an older Node.js is accepted" no node_ok "$tmp/root/web/.node-version" "$pkg"
echo '{}' >"$pkg"
is "a package.json without a minimum is accepted" no node_ok "$tmp/root/web/.node-version" "$pkg"
is "web/.node-version is exact and meets the minimum in web/package.json" yes \
  node_ok "$root/web/.node-version" "$root/web/package.json"

echo "actions-pinned: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
