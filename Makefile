TEST_PACKAGES ?= ./...
TEST_RUN ?= .
TEST_FLAGS ?=

.PHONY: test test-integration test-race test-e2e-check package-offline prepare-defaults

# Local feedback: use TEST_PACKAGES / TEST_RUN to select the affected scope.
# Stage regression: test-integration already includes core; do not run both in sequence.
test: TEST_TIMEOUT ?= 12m
test:
	go test $(TEST_FLAGS) -timeout=$(TEST_TIMEOUT) $(TEST_PACKAGES) -run '$(TEST_RUN)'

test-integration: TEST_TIMEOUT ?= 8m
test-integration:
	go test $(TEST_FLAGS) -tags=integration -timeout=$(TEST_TIMEOUT) $(TEST_PACKAGES) -run '$(TEST_RUN)'

test-race: TEST_TIMEOUT ?= 8m
test-race:
	go test $(TEST_FLAGS) -race -tags=integration -timeout=$(TEST_TIMEOUT) $(TEST_PACKAGES) -run '$(TEST_RUN)'

# Compilation only. Browser functions and long/capacity measurements are opt-in
# e2e scenarios with separate switches; see docs/testing.zh.md.
test-e2e-check:
	go test $(TEST_FLAGS) -tags=e2e $(TEST_PACKAGES) -run '^$$'

# Pass paths through the environment rather than interpolating them into shell code.
package-offline: export TEAMX_OFFLINE_ARCHIVE = $(ARCHIVE)
package-offline: export TEAMX_OFFLINE_OUTPUT = $(OUTPUT)
package-offline:
	node scripts/package-offline.mjs

# Stop the development service before refreshing its versioned initial templates.
prepare-defaults: export TEAMX_DEFAULTS_CONFIG = $(CONFIG)
prepare-defaults:
	node scripts/prepare-team-defaults.mjs "$${TEAMX_DEFAULTS_CONFIG:-.teamx/config.toml}"

.PHONY: build
build:
	go build -o bin/teamx ./cmd/teamx

ifneq ($(filter build,$(MAKECMDGOALS)),)
ifeq ($(shell go env GOHOSTOS GOHOSTARCH GOOS GOARCH),darwin arm64 darwin arm64)
build: bin/teamx-mac-control bin/teamx-worktab

bin/teamx-worktab: internal/computer/browser/native/main.go $(wildcard internal/computer/browser/registration/*.go)
	go build -o "$@" ./internal/computer/browser/native

bin/teamx-mac-control: packaging/computer/local/Control.swift scripts/build-mac-control.sh
	mkdir -p bin
	/bin/sh scripts/build-mac-control.sh "$@"
endif
endif
