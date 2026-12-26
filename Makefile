GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.11.0

.PHONY: check go vuln web-deps web e2e

check: go vuln web e2e

go:
	go vet ./...
	go test -race ./...

vuln:
	go run $(GOVULNCHECK) ./...

web-deps:
	cd web && npm ci

web: web-deps
	cd web && npm run typecheck && npm test && npm run build

# Needs once: cd web && npx playwright install chromium
e2e: web-deps
	cd web && npm run e2e
