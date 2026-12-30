# Every target that CI, the hooks and CLAUDE.md rely on. A missing input fails its target.
# Tests: scripts/makefile_test.sh

GO            ?= go
GOLANGCI_LINT ?= golangci-lint
SQLC          ?= $(GO) tool sqlc
NPM           ?= npm
COMPOSE       ?= docker compose -p heimdall -f infra/local/docker-compose.yml

# The hooks test is listed by name so that losing it fails the check instead of skipping it.
SCRIPT_TESTS := $(wildcard scripts/*_test.sh) .claude/hooks/hooks_test.sh

.PHONY: check lint test test-integration generate generate-check web-check script-tests security-scan up down

## check: everything CI runs. Needs no running services.
check: lint test generate-check web-check script-tests

lint:
	$(GOLANGCI_LINT) run ./...

test:
	$(GO) test -race ./...

## test-integration: tests behind //go:build integration. Needs `make up`.
test-integration:
	$(GO) test -race -tags integration -count=1 ./...

generate:
	$(SQLC) generate

## generate-check: fails when the committed sqlc output differs from a fresh generate.
generate-check:
	$(SQLC) generate
	@if [ -n "$$(git status --porcelain -- internal/store/db)" ]; then \
		echo "internal/store/db is out of date: run make generate and commit the result" >&2; \
		git status --porcelain -- internal/store/db >&2; \
		exit 1; \
	fi

## web-check: lint, typecheck and tests for web/. Expects `npm ci` to have run.
web-check:
	cd web && $(NPM) run lint && $(NPM) run typecheck && $(NPM) run test

## script-tests: every scripts/*_test.sh and the Claude Code hooks test.
script-tests:
	@failed=; \
	for t in $(SCRIPT_TESTS); do bash "$$t" || failed="$$failed $$t"; done; \
	if [ -n "$$failed" ]; then echo "failed:$$failed" >&2; exit 1; fi

## security-scan: known vulnerabilities, secrets and unsafe config. Needs the network and Docker.
## PARTS limits it, e.g. `make security-scan PARTS="go npm"`.
security-scan:
	GO="$(GO)" NPM="$(NPM)" scripts/security-scan.sh $(PARTS)

up:
	$(COMPOSE) up -d --wait

## down: stops the stack and deletes its volumes, so the next `make up` starts empty.
down:
	$(COMPOSE) down -v
