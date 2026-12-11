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

# Live-run settings. Put them all in env.json (copy env.example.json; every key is listed, an empty
# value means "use the default"). The binary also reads TS_URL / TS_USER / TS_PASSWORD / TS_FS from the
# environment, which override the file (make exports command-line values to it, so they are not echoed).
#   make run                       # uses ./env.json
#   make run CONFIG=my-env.json
#   make run TS_URL=https://gui TS_USER=admin TS_PASSWORD=... TS_FS=fs1
# The wrong-password (401) cases never run from make: they are only enabled by caps in env.json or
# --caps auth_negative, and no target here sets either.
export TS_URL TS_USER TS_PASSWORD
TS_FS       ?=
CONFIG      ?=
ifneq ($(CONFIG),)
  CONFIG_ARG = --config "$(CONFIG)"
endif
FS_ARG      = $(if $(TS_FS),--filesystem "$(TS_FS)",)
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
	@echo "  run             uses ./env.json (or CONFIG=file); TS_* variables override it. [RUN_ARGS='--filter ^fileset']"
	@echo "  list-cases      list case ids without contacting a GUI"
	@echo "  cleanup-stale   delete leftover csits-* filesets (filesystem from env.json or TS_FS)"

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
	$(BIN) $(CONFIG_ARG) $(FS_ARG) $(TLS_ARG) $(RUN_ARGS)

list-cases: build
	$(BIN) --list-cases

cleanup-stale: build
	$(BIN) --cleanup-stale $(CONFIG_ARG) $(FS_ARG) $(TLS_ARG) $(RUN_ARGS)

clean:
	rm -rf $(BIN_DIR)
