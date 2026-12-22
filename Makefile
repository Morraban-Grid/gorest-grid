GOLANGCI_LINT_VERSION := v2.16.0
GOVULNCHECK_VERSION := v1.11.0
KIN_OPENAPI_VERSION := v0.154.0
BIN := $(CURDIR)/bin

.PHONY: build test test-unit cover lint vuln openapi image concurrency e2e load check up down

build:
	CGO_ENABLED=0 go build -trimpath -o $(BIN)/gorest-grid ./cmd/gorest-grid

test: ## all tests; needs Docker
	go test -race -count=1 ./...

test-unit: ## tests that need no Docker
	go test -race -count=1 -short ./...

cover:
	./scripts/check-coverage.sh

$(BIN)/golangci-lint-$(GOLANGCI_LINT_VERSION):
	GOBIN=$(BIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	mv $(BIN)/golangci-lint $@

lint: $(BIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)
	$< run

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

openapi:
	go run github.com/getkin/kin-openapi/cmd/validate@$(KIN_OPENAPI_VERSION) -- api/openapi.yaml

image: ## build for every supported platform (NFR-12)
	docker buildx build --platform linux/amd64,linux/arm64 --output type=cacheonly .

concurrency: ## race tests repeated, because passing once proves little
	go test -race -count=20 -run '^TestConcurrency' ./internal/httpapi

e2e: ## end to end against containers on ports 18081, 18082 and 15433
	go test -tags e2e -count=1 -v ./test

load: ## load tests against a throwaway stack on ports 18083 and 15434
	./scripts/load.sh

check: lint test concurrency cover vuln openapi image e2e

up:
	docker compose up --build -d --wait

down:
	docker compose down
