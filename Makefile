GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.11.0

.PHONY: check go vuln

check: go vuln

go:
	go vet ./...
	go test -race ./...

vuln:
	go run $(GOVULNCHECK) ./...
