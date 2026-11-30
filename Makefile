.DEFAULT_GOAL := help
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build check fmt test example help

build: ## Build bin/accord
	go build -trimpath -ldflags "-X main.version=$(VERSION)" -o bin/accord ./cmd/accord

check: ## Everything: formatting, vet, tests, and the example in good standing. The definition of done
	@test -z "$$(gofmt -l .)" || { echo "Not formatted (run make fmt):"; gofmt -l .; exit 1; }
	go vet ./...
	go test ./...
	@$(MAKE) --no-print-directory build
	bin/accord -C examples/toolshed snapshot --check
	bin/accord -C examples/toolshed check
	@echo "check: ok"

fmt: ## Format the Go code
	gofmt -w .

test: ## Run the tests. ARGS="-run TestName ./cmd/accord" for some of them
	go test $(or $(ARGS),./...)

example: build ## Build the example's interface into tmp/site
	bin/accord -C examples/toolshed build --out $(CURDIR)/tmp/site

help: ## Every target
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*## "}{printf "  make %-9s %s\n", $$1, $$2}'
