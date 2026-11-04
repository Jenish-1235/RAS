MODULE  := github.com/Jenish-1235/ras
BIN     := bin/ras
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -X $(MODULE)/internal/version.Version=$(VERSION) -X $(MODULE)/internal/version.Commit=$(COMMIT)

GOLANGCI_LINT ?= $(shell go env GOPATH)/bin/golangci-lint
GOVULNCHECK   := go run golang.org/x/vuln/cmd/govulncheck@v1.1.4

.PHONY: all build build-go web dev-server dev-web test lint clean

all: build

## build: dashboard + single ras binary with the dashboard embedded
build: web build-go

## build-go: ras binary only (serves a notice instead of the dashboard if web/dist is empty)
build-go:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/ras

## web: install dashboard deps and build into web/dist
web:
	pnpm --dir web install --frozen-lockfile
	pnpm --dir web build
	@touch web/dist/.gitkeep

## dev-server: run the control plane on :8080
dev-server:
	go run ./cmd/ras server --addr :8080

## dev-web: run the dashboard with hot reload on :5173, proxying the API to :8080
dev-web:
	pnpm --dir web dev

## test: Go tests with the race detector
test:
	go test -race ./...

## lint: golangci-lint, known-vulnerability scan, TypeScript type check and design-token check
lint:
	$(GOLANGCI_LINT) run ./...
	$(GOVULNCHECK) ./...
	pnpm --dir web typecheck
	pnpm --dir web lint:tokens

clean:
	rm -rf bin
	find web/dist -mindepth 1 ! -name .gitkeep -delete
