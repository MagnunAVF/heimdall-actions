#!/usr/bin/env bash
# Tests for scripts/security-scan.sh. go, npm and docker are fakes that log their arguments, so
# this never downloads anything or starts a container. Run: bash scripts/security-scan_test.sh
set -u

here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

proj="$tmp/proj" bin="$tmp/bin" log="$tmp/calls.log"
mkdir -p "$proj/scripts" "$proj/infra/local" "$proj/web" "$bin"
cp "$here/security-scan.sh" "$proj/scripts/" 2>/dev/null
printf 'services:\n  a:\n    image: postgres:1\n  b:\n    image: redis:2\n' >"$proj/infra/local/docker-compose.yml"

# Each fake prints FAKE_<X>_OUT and exits with FAKE_<X>_CODE.
cat >"$bin/go" <<'EOF'
#!/usr/bin/env bash
echo "go $*" >>"$CALLS"
echo "${FAKE_GO_OUT:-No vulnerabilities found.}"
exit "${FAKE_GO_CODE:-0}"
EOF
cat >"$bin/npm" <<'EOF'
#!/usr/bin/env bash
echo "npm $*" >>"$CALLS"
default='{"vulnerabilities": {}, "metadata": {"vulnerabilities": {"total": 0}}}'
echo "${FAKE_NPM_OUT:-$default}"
exit "${FAKE_NPM_CODE:-0}"
EOF
cat >"$bin/docker" <<'EOF'
#!/usr/bin/env bash
echo "docker $*" >>"$CALLS"
empty='{"Results": []}'
case "$*" in
  info*) exit "${FAKE_INFO_CODE:-0}" ;;
  *--download-db-only*) exit "${FAKE_DB_CODE:-0}" ;;
  *" fs "*) echo "${FAKE_REPO_OUT:-$empty}"; exit "${FAKE_REPO_CODE:-0}" ;;
  *redis:2) echo "${FAKE_REDIS_OUT:-$empty}"; exit "${FAKE_REDIS_CODE:-0}" ;;
  *) echo "$empty" ;;
esac
EOF
chmod +x "$bin"/*

pass=0 fail=0
# check <name> <want-exit> <want-lines: each must be in the output; "!x" must not> -- <args...>
check() {
  local name=$1 want_code=$2 want=$3
  shift 4
  local out code line problem=""
  : >"$log"
  out=$(CALLS="$log" GO="${T_GO:-$bin/go}" NPM="${T_NPM:-$bin/npm}" DOCKER="${T_DOCKER:-$bin/docker}" \
    bash "$proj/scripts/security-scan.sh" "$@" 2>&1)
  code=$?
  [ "$code" = "$want_code" ] || problem="exit $code, want $want_code"
  while IFS= read -r line; do
    case "$line" in
      "") ;;
      "!"*) [[ "$out" == *"${line#!}"* ]] && problem="$problem; has \"${line#!}\"" ;;
      *) [[ "$out" == *"$line"* ]] || problem="$problem; lacks \"$line\"" ;;
    esac
  done <<<"$want"
  if [ -z "$problem" ]; then pass=$((pass + 1)); else
    fail=$((fail + 1)); printf 'FAIL %s: %s\n  output: %s\n' "$name" "$problem" "$out"
  fi
}
# called <name> <yes|no> <substring of the call log of the last check>
called() {
  local got=no
  grep -qF -- "$3" "$log" && got=yes
  if [ "$got" = "$2" ]; then pass=$((pass + 1)); else
    fail=$((fail + 1)); echo "FAIL $1: called=$got want $2 ($3)"
  fi
}

npm_vuln='{"vulnerabilities": {"minimatch": {"severity": "high", "range": "1.0 - 1.2", "fixAvailable": true,
  "via": [{"title": "CPU DoS", "url": "https://github.com/advisories/GHSA-aaaa"}]}},
  "metadata": {"vulnerabilities": {"total": 1}}}'
# One CVE in two packages, as Alpine images usually report it.
image_vuln='{"Results": [{"Target": "redis:2", "Vulnerabilities": [
  {"VulnerabilityID": "CVE-2026-2", "PkgName": "libssl", "InstalledVersion": "3.0", "FixedVersion": "3.1", "Severity": "HIGH", "Title": "DoS"},
  {"VulnerabilityID": "CVE-2026-2", "PkgName": "libcrypto", "InstalledVersion": "3.0", "FixedVersion": "3.1", "Severity": "HIGH", "Title": "DoS"}]}]}'
repo_found='{"Results": [
  {"Target": "x.sh", "Secrets": [{"RuleID": "aws-key", "Severity": "CRITICAL", "Title": "AWS key", "StartLine": 7, "Match": "key=SENSITIVE"}]},
  {"Target": "infra/pod.yaml", "Misconfigurations": [{"ID": "KSV-1", "Severity": "HIGH", "Title": "Runs as root", "CauseMetadata": {"StartLine": 9}}]}]}'

check "everything clean" 0 "| go | clean |
| npm | clean |
| repo | clean |
| image postgres:1 | clean |
| image redis:2 | clean |" --
called "scans our packages, not node_modules" yes "govulncheck ./cmd/... ./internal/..."
called "skips .env files"  yes "**/.env"
called "read-only mount"   yes ":/repo:ro"
called "no docker socket"  no "docker.sock"
called "image is pinned by digest" yes "@sha256:"

FAKE_GO_CODE=3 FAKE_GO_OUT="Vulnerability #1: GO-2026-1
      #1: a.go:1:1: first trace
      #2: b.go:1:1: second trace" \
  check "go findings, one trace each" 1 "| go | findings |
GO-2026-1
first trace
!second trace
| npm | clean |" --
FAKE_GO_CODE=1 FAKE_GO_OUT="cannot reach vuln.go.dev" \
  check "go scan crashes" 3 "| go | FAILED |
cannot reach vuln.go.dev" --
FAKE_NPM_CODE=1 FAKE_NPM_OUT="$npm_vuln" \
  check "npm findings" 1 "| npm | findings |
minimatch
high
GHSA-aaaa" --
FAKE_NPM_CODE=1 FAKE_NPM_OUT='{"message": "ECONNREFUSED", "error": {"summary": ""}}' \
  check "npm registry down" 3 "| npm | FAILED |
ECONNREFUSED" --
FAKE_NPM_CODE=1 FAKE_NPM_OUT='not json' \
  check "npm prints garbage" 3 "| npm | FAILED |" --
FAKE_REPO_CODE=10 FAKE_REPO_OUT="$repo_found" \
  check "repo findings, secret value hidden" 1 "| repo | findings |
CRITICAL aws-key x.sh:7 AWS key
HIGH KSV-1 infra/pod.yaml:9 Runs as root
!SENSITIVE" --
FAKE_REDIS_CODE=10 FAKE_REDIS_OUT="$image_vuln" \
  check "one image has findings, one line per CVE" 1 "| image redis:2 | findings |
HIGH CVE-2026-2 libcrypto, libssl 3.0 -> 3.1 DoS
| image postgres:1 | clean |" --
FAKE_REDIS_CODE=1 \
  check "one image cannot be scanned" 3 "| image redis:2 | FAILED |
| image postgres:1 | clean |" --
FAKE_REDIS_CODE=10 FAKE_REDIS_OUT="not json" \
  check "Trivy prints garbage" 3 "| image redis:2 | FAILED |" --
FAKE_DB_CODE=1 \
  check "Trivy database download fails" 3 "| repo | FAILED |
| image redis:2 | FAILED |
| go | clean |" --
FAKE_GO_CODE=3 FAKE_REDIS_CODE=1 \
  check "findings win over a failed scan" 1 "| go | findings |
| image redis:2 | FAILED |" --

# Missing tools are never reported as clean.
T_GO=/none/go \
  check "go missing" 3 "| go | NOT RUN |
!| go | clean |" --
T_NPM=/none/npm \
  check "npm missing" 3 "| npm | NOT RUN |" --
T_DOCKER=/none/docker \
  check "docker missing" 3 "| repo | NOT RUN |
| images | NOT RUN |
| go | clean |" --
FAKE_INFO_CODE=1 \
  check "docker daemon down" 3 "| repo | NOT RUN |" --

# Parts.
check "only go" 0 "| go | clean |
!| npm |
!| repo |" -- go
called "go part starts no container" no "docker"
check "go and npm" 0 "| go | clean |
| npm | clean |
!| repo |" -- go npm
check "images only" 0 "| image redis:2 | clean |
!| repo |" -- images
check "unknown part" 2 "usage:" -- nope

# The Makefile has the target, and `make check` does not need the network.
if grep -q '^security-scan:' "$here/../Makefile"; then pass=$((pass + 1)); else
  fail=$((fail + 1)); echo "FAIL Makefile has no security-scan target"
fi
if grep -E '^check:' "$here/../Makefile" | grep -q security-scan; then
  fail=$((fail + 1)); echo "FAIL make check runs security-scan"
else pass=$((pass + 1)); fi

echo "security-scan: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
