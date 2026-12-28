GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.11.0

.PHONY: check go vuln web-deps web e2e docs

check: go vuln web e2e

go:
	go vet ./...
	go test -race -timeout 30m ./...

vuln:
	go run $(GOVULNCHECK) ./...
	cd web && npm audit --omit=dev --audit-level=high

web-deps:
	cd web && npm ci

web: web-deps
	cd web && npm run typecheck && npm test && npm run build

# Needs once: cd web && npx playwright install chromium
e2e: web-deps
	cd web && npm run e2e

# The public site, built into site/. Needs uv.
docs:
	uvx --from mkdocs==1.6.1 --with mkdocs-material==9.8.3 mkdocs build --strict
