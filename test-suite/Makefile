###############################################################################
# CSI REST API compatibility test suite (standalone Go module).
#
# Run from this directory (make <target>) or from the repo root
# (make test-suite-<target>, see the single delegating rule in ../Makefile).
#
# build, vet, test and manifest-check need NO live GUI and are safe for CI.
# run / cleanup-stale / list-cases talk to a live GUI and are never part of CI.
###############################################################################

SHELL   = /bin/bash
GO     ?= go
BIN_DIR = bin
BIN     = $(BIN_DIR)/csi-api-suite

# Live-run settings. TS_URL / TS_USER / TS_PASSWORD are read by the binary from the
# environment (make exports command-line values to it), so they are not echoed here.
#   make run TS_URL=https://gui TS_USER=admin TS_PASSWORD=... TS_FS=fs1
export TS_URL TS_USER TS_PASSWORD
TS_FS       ?=
RUN_ARGS    ?=
INSECURE    ?= 0
ifeq ($(INSECURE),1)
  TLS_ARG = --insecure-skip-verify
endif

.DEFAULT_GOAL := help
.PHONY: help build vet test manifest-check check run list-cases cleanup-stale clean

help:
	@echo "Targets (no GUI needed):"
	@echo "  build           go build ./... and produce $(BIN)"
	@echo "  vet             go vet ./..."
	@echo "  test            go test ./... (unit tests, no network)"
	@echo "  manifest-check  drift check: driver REST calls vs manifest/endpoints.yaml"
	@echo "  check           build + vet + test + manifest-check"
	@echo "Targets (need a live GUI; NOT for CI):"
	@echo "  run             TS_URL= TS_USER= TS_PASSWORD= TS_FS= [INSECURE=1] [RUN_ARGS='--junit out.xml --json out.json']"
	@echo "  list-cases      list case ids without contacting a GUI"
	@echo "  cleanup-stale   delete leftover csits-* objects (needs TS_FS)"

build:
	$(GO) build ./...
	@mkdir -p $(BIN_DIR)
	$(GO) build -o $(BIN) ./cmd/csi-api-suite

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

# Path-level drift check between the driver source and the manifest.
# Exit 1 if the driver uses an endpoint that is not in the manifest.
manifest-check:
	./tools/check-manifest.sh

check: build vet test manifest-check

run: build
	$(BIN) --filesystem "$(TS_FS)" $(TLS_ARG) $(RUN_ARGS)

list-cases: build
	$(BIN) --list-cases

cleanup-stale: build
	$(BIN) --cleanup-stale --filesystem "$(TS_FS)" $(TLS_ARG) $(RUN_ARGS)

clean:
	rm -rf $(BIN_DIR)
