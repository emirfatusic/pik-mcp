BINARY  := bin/pik
CMD     := ./cmd/pik

.PHONY: build run test vet tidy clean help

build: ## Build the binary to ./$(BINARY)
	@mkdir -p bin
	go build -o $(BINARY) $(CMD)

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
