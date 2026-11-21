BINARY  := bin/pik
CMD     := ./cmd/pik
PKG     := github.com/mustafaGlobal/pik-mcp/internal/version
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)

.PHONY: build run test vet tidy clean help

build: ## Build the binary to ./$(BINARY)
	@mkdir -p bin
	go build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) $(CMD)

run: ## Run the CLI
	go run $(CMD)

test: ## Run tests
	go test ./...

vet: ## Run go vet
	go vet ./...

tidy: ## Tidy go modules
	go mod tidy

clean: ## Remove built binary
	rm -f $(BINARY)

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

.DEFAULT_GOAL := help
