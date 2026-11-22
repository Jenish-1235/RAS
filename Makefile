# RAS: the commands a change has to pass before it is handed off.

.PHONY: ui test lint vuln build cli

test:
	go test -race -count=1 ./...

lint:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed on:"; gofmt -l .; exit 1)
	go vet ./...

# Known vulnerabilities in code RAS actually calls. Pinned: AGENTS.md asks
# that every tool be.
vuln:
	go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...

build:
	go build -o ras ./cmd/ras

# The command line for the machines that run it: pipelines and hosts fetch
# one of these from a running RAS at /cli/.
cli:
	mkdir -p dist
	GOOS=linux  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/ras-linux-amd64 ./cmd/ras
	GOOS=linux  GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/ras-linux-arm64 ./cmd/ras
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/ras-darwin-arm64 ./cmd/ras
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/ras-darwin-amd64 ./cmd/ras
	cd dist && shasum -a 256 ras-* > SHA256SUMS

# The screen: built from web/ into internal/ui/app, which is committed.
ui:
	cd web && npm ci --no-audit --no-fund && npm run build
