GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.11.0
# The same version in ci.yml.
GOLANGCI := github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0

.PHONY: check go lint vuln security web-deps web e2e docs hooks

check: go lint vuln security web e2e

PKG ?= ./...
# The race detector is on; CI keeps it for the check before a release (RACE=). It slows the tests so much
# that two packages at a time are enough: each has its PostgreSQL.
RACE ?= -race -p 2
go:
	go test $(RACE) -timeout 30m $(PKG)

lint:
	go run $(GOLANGCI) run

# Needs uv. The rules come from semgrep.dev; nothing about the code is sent.
# The rule left out expects HTML pages written by hand; every answer here says its type, with nosniff.
security:
	uvx semgrep@1.190.0 scan --config p/default --metrics=off --error --quiet --jobs 2 \
		--exclude-rule go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter \
		--exclude web/e2e --exclude '*.test.ts' --exclude '*.test.tsx'

vuln:
	go run $(GOVULNCHECK) ./...
	cd web && npm audit --omit=dev --audit-level=high

web-deps:
	cd web && npm ci

web: web-deps
	cd web && npm ci --prefix tools/api-types
	cd web && npm run typecheck && npm test && npm run build

# Needs once: cd web && npx playwright install chromium
e2e: web-deps
	cd web && npm run e2e

# The public site, built into site/. Needs uv.
docs:
	uvx --from mkdocs==1.6.1 --with mkdocs-material==9.8.3 mkdocs build --strict

# Once per clone: lint and security before each push, since CI runs them before a release only.
hooks:
	git config core.hooksPath .githooks
