# codex-audio-cli — zero-dependency Go build using only the standard library.
# Windows: run these targets from Git Bash, or use plain `go build ./...`.

BINARY   := codex-audio
BIN_DIR  := bin
CMD      := ./cmd/codex-audio
MODULE   := github.com/Lucas-vdr-a11y/codex-audio-cli
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0-dev)
COMMIT   ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE     ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)

ifeq ($(OS),Windows_NT)
EXE := .exe
else
EXE :=
endif

LDFLAGS := -s -w \
	-X $(MODULE)/internal/version.Version=$(VERSION) \
	-X $(MODULE)/internal/version.Commit=$(COMMIT) \
	-X $(MODULE)/internal/version.Date=$(DATE)

.PHONY: all build install test test-live test-race cover vet fmt fmt-check lint smoke dist clean help

all: lint test build

build: ## Build the CLI for the current platform into bin/
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY)$(EXE) $(CMD)

install: ## go install into $GOBIN (or $GOPATH/bin)
	go install -trimpath -ldflags "$(LDFLAGS)" $(CMD)

test: ## Run all tests
	go test ./...

test-live: ## Run the opt-in live end-to-end tests against the real Sound service (uses ~/.codex/auth.json and generation quota)
	CODEX_AUDIO_LIVE=1 go test ./e2e -v -count=1 -timeout 30m

test-race: ## Run tests with the race detector
	go test -race ./...

cover: ## Write coverage.out and print the per-function summary
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

vet: ## Run go vet
	go vet ./...

fmt: ## Format all Go sources
	gofmt -w .

fmt-check: ## Fail if any Go source is not gofmt-clean
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

lint: fmt-check vet ## Formatting check plus go vet (the repo's lint gate)

smoke: build ## Run the contract smoke checks against the built binary
	./$(BIN_DIR)/$(BINARY)$(EXE) --version
	./$(BIN_DIR)/$(BINARY)$(EXE) --help > /dev/null
	./$(BIN_DIR)/$(BINARY)$(EXE) capabilities --json > /dev/null
	@./$(BIN_DIR)/$(BINARY)$(EXE) auth status --json > /dev/null; rc=$$?; \
	  if [ $$rc -eq 0 ] || [ $$rc -eq 4 ]; then echo "auth status -> exit $$rc OK"; else echo "unexpected auth status exit $$rc"; exit 1; fi

dist: ## Cross-compile release binaries into dist/ (darwin, linux, windows; amd64, arm64)
	@for os in darwin linux windows; do for arch in amd64 arm64; do \
	  ext=""; [ "$$os" = "windows" ] && ext=".exe"; \
	  out="dist/$(BINARY)_$${os}_$${arch}$${ext}"; \
	  echo "building $$out"; \
	  GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o "$$out" $(CMD) || exit 1; \
	done; done

clean: ## Remove build output
	rm -rf $(BIN_DIR) dist coverage.out

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-12s %s\n", $$1, $$2}'
