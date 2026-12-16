# MILE (Milestones, Insight, Learning & Evidence) - Build, Test, Boundary & License Verification Makefile
# Usage:
#   make build           - Build the Community edition binary (./bin/mile)
#   make test            - Run unit tests
#   make test-race       - Run unit tests with the Go race detector (needs cgo; CI runs it on Linux)
#   make vet             - Run go vet
#   make staticcheck     - Run staticcheck
#   make fmt-check       - Verify all Go files are formatted with gofmt
#   make boundary-check  - Verify that no ee/ folder exists and that the dependency graph holds no
#                          other module of the MILE organisation, such as the private Enterprise edition
#   make extension-test  - Build and test test/extension-module from a copy outside this module's tree
#   make license-check   - Verify linked modules match the approved permissive allowlist
#   make container       - Build the container image (IMAGE, VERSION; needs Docker)
#   make container-smoke - Build the image and run deploy/smoke-test.sh against it
#   make generate        - Run SQLc code generation (Phase 2+)
#   make ui              - Build static SvelteKit frontend bundle (Phase 4+)
#   make clean           - Remove build artifacts in ./bin

GO          ?= go
GOFMT       ?= gofmt
SQLC        ?= sqlc
GO_LICENSES ?= go-licenses
STATICCHECK ?= staticcheck
BIN_DIR     := bin
BINARY      := $(BIN_DIR)/mile
ORG         := github.com/Milestones-Insights-Learning-Evidence
MODULE      := $(ORG)/MILE
IMAGE       ?= mile:dev
VERSION     ?= dev

# Approved permissive runtime module allowlist (see docs/governance/DEPENDENCY_LICENSES.md)
APPROVED_MODULES := \
	github.com/Milestones-Insights-Learning-Evidence/MILE \
	github.com/prometheus/client_golang \
	github.com/beorn7/perks \
	github.com/cespare/xxhash/v2 \
	github.com/munnerz/goautoneg \
	github.com/prometheus/client_model \
	github.com/prometheus/common \
	github.com/prometheus/procfs \
	golang.org/x/sys \
	google.golang.org/protobuf

.PHONY: all build test test-race vet staticcheck fmt-check boundary-check extension-test license-check container container-smoke generate ui clean

all: fmt-check vet staticcheck boundary-check license-check test extension-test build

build:
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -o $(BINARY) ./cmd/mile

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

staticcheck:
	@command -v $(STATICCHECK) >/dev/null 2>&1 || \
		{ echo "ERROR: staticcheck not installed. Install it with: go install honnef.co/go/tools/cmd/staticcheck@latest"; exit 1; }
	$(STATICCHECK) ./...
	@echo "OK: staticcheck passed."

fmt-check:
	@unformatted=$$($(GOFMT) -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "ERROR: The following Go files are not formatted with gofmt:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi
	@echo "OK: All Go files are properly formatted."

# The Enterprise edition lives in a private repository and imports this module, never
# the other way round (ADR-06). Any other module of the MILE organisation in this
# module's dependency graph is therefore an error, whatever the private repository is called.
boundary-check:
	@if [ -e ee ]; then \
		echo "ERROR: ee/ must not exist. Enterprise code belongs in the private repository (ADR-06)."; \
		exit 1; \
	fi
	@others=$$($(GO) list -m all | awk '{print $$1}' | grep '^$(ORG)/' | grep -vx '$(MODULE)' || true); \
	if [ -n "$$others" ]; then \
		echo "ERROR: The dependency graph contains another module of the MILE organisation:"; \
		echo "$$others"; \
		exit 1; \
	fi
	@echo "OK: No ee/ folder, and no other MILE organisation module in the dependency graph."

# Copies test/extension-module into a new temporary directory outside this module's
# tree, points it at this checkout and runs its test. The test registers a stub through
# package extension and starts the server through package app, which is how a separate
# repository uses MILE (plan section 6.4). Set EXTENSION_TEST_DIR to choose the
# directory; CI passes the runner's temporary directory, which is discarded after the job.
EXTENSION_TEST_DIR ?=

extension-test:
	@dir="$(EXTENSION_TEST_DIR)"; \
	if [ -z "$$dir" ]; then dir="$$(mktemp -d)"; fi; \
	echo "Copying test/extension-module to $$dir"; \
	mkdir -p "$$dir" && \
	cp -R test/extension-module/. "$$dir" && \
	cd "$$dir" && \
	$(GO) mod edit -replace=$(MODULE)=$(CURDIR) && \
	$(GO) vet ./... && \
	$(GO) test -count=1 ./...
	@echo "OK: An extension built outside this module registers through the bridge and starts MILE."

# Gates the modules actually linked into the shipped binary, for the GOOS/GOARCH that
# is distributed (linux/amd64 containers). `go list -m all` must NOT be used here:
# module-graph pruning still reports test-only dependencies of dependencies (testify,
# kingpin, json-iterator, ...) that are never compiled into bin/mile, so it fails the
# gate on software MILE does not distribute. That is exactly the distributed-vs-build-tool
# distinction in docs/governance/DEPENDENCY_LICENSES.md section 2.
LINKED_MODULES = $(sort $(shell GOOS=linux GOARCH=amd64 $(GO) list -deps -f "{{with .Module}}{{.Path}}{{end}}" ./cmd/mile))

license-check:
	@for mod in $(LINKED_MODULES); do \
		allowed=0; \
		for ok in $(APPROVED_MODULES); do \
			if [ "$$mod" = "$$ok" ]; then allowed=1; break; fi; \
		done; \
		if [ "$$allowed" -eq 0 ]; then \
			echo "ERROR: Module '$$mod' is linked into a shipped binary but is not on the approved permissive allowlist."; \
			echo "Verify its SPDX license (NFR-03), then update docs/governance/DEPENDENCY_LICENSES.md section 4 and APPROVED_MODULES in this Makefile."; \
			exit 1; \
		fi; \
	done
	@if command -v $(GO_LICENSES) >/dev/null 2>&1; then \
		$(GO_LICENSES) check ./cmd/mile --disallowed_types=forbidden,restricted,reciprocal,unknown; \
	else \
		echo "INFO: go-licenses not installed locally; CI runs it. Install: go install github.com/google/go-licenses@latest"; \
	fi
	@echo "OK: All distributed Go modules satisfy the permissive license allowlist (NFR-03)."

container:
	docker build -f deploy/Dockerfile --build-arg VERSION=$(VERSION) -t $(IMAGE) .

container-smoke: container
	bash deploy/smoke-test.sh $(IMAGE) $(VERSION)

generate:
	@if command -v $(SQLC) >/dev/null 2>&1; then \
		$(SQLC) generate; \
	else \
		echo "INFO: sqlc not installed; skipping code generation (configured in Phase 2)."; \
	fi

ui:
	@if [ -d "ui/node_modules" ]; then \
		cd ui && npm run build; \
	else \
		echo "INFO: ui/node_modules not present; UI build activates in Phase 4."; \
	fi

clean:
	rm -rf $(BIN_DIR)
