VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
BUILD_FLAGS := -ldflags "\
  -X github.com/manifest-network/manifest-node-exporter/cmd/manifest-node-exporter.Version=$(VERSION) \
  -X github.com/manifest-network/manifest-node-exporter/cmd/manifest-excluded-supply-exporter.Version=$(VERSION)"
NODE_TAGS := manifest,manifest_node_exporter
SUPPLY_TAGS := manifest,manifest_excluded_supply_exporter
ALL_TAGS := $(NODE_TAGS),$(SUPPLY_TAGS)

#### Build ####
build: ## Build the binary
	@echo "--> Building development binary (version: $(VERSION))"
	@go build $(BUILD_FLAGS) -tags $(NODE_TAGS) -o bin/manifest-node-exporter ./cmd-bin/manifest-node-exporter
	@go build $(BUILD_FLAGS) -tags $(SUPPLY_TAGS) -o bin/manifest-excluded-supply-exporter ./cmd-bin/manifest-excluded-supply-exporter

.PHONY: build

#### Test ####
test: ## Run tests
	@echo "--> Running tests"
	@go test -v -race -tags $(NODE_TAGS) ./...
	@go test -v -race -tags $(SUPPLY_TAGS) ./...

.PHONY: test

#### Coverage ####
COV_ROOT ?= /tmp/manifest-node-exporter-coverage
COV_PROFILE := $(COV_ROOT)/coverage-merged.out

coverage: ## Run all collector tests in one coverage profile
	@mkdir -p "$(COV_ROOT)"
	@go test -v -race -timeout 30m -tags $(ALL_TAGS) -coverpkg=./... -coverprofile="$(COV_PROFILE)" ./...
	@go tool cover -func="$(COV_PROFILE)"
	@go tool cover -html="$(COV_PROFILE)" -o coverage.html
	@echo "--> Coverage report available at coverage.html"

.PHONY: coverage

####  Linting  ####
golangci_version=v2.16.0
golangci_lint_cmd=go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(golangci_version)

lint:
	@echo "--> Running linter"
	@$(golangci_lint_cmd) run ./... --build-tags $(ALL_TAGS) --timeout 15m

lint-fix:
	@echo "--> Running linter and fixing issues"
	@$(golangci_lint_cmd) run ./... --build-tags $(ALL_TAGS) --fix --timeout 15m

.PHONY: lint lint-fix

#### FORMAT ####
goimports_version=v0.54.0

format: ## Run formatter (goimports)
	@echo "--> Running goimports"
	@find . -name '*.go' ! -name '*.pb.go' -exec go run golang.org/x/tools/cmd/goimports@$(goimports_version) -w -local github.com/manifest-network/manifest-node-exporter {} +

.PHONY: format

#### GOVULNCHECK ####
govulncheck_version=v1.11.0
govulncheck_cmd=go run golang.org/x/vuln/cmd/govulncheck@$(govulncheck_version)

govulncheck: ## Run govulncheck
	@echo "--> Running govulncheck"
	@$(govulncheck_cmd) -tags $(NODE_TAGS) ./...
	@$(govulncheck_cmd) -tags $(SUPPLY_TAGS) ./...

.PHONY: govulncheck
