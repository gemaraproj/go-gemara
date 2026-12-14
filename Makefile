# Makefile for go-gemara
# Purpose: provide convenient local targets for building, testing and basic CI parity.

REPO_ROOT := $(shell git rev-parse --show-toplevel)
PKGS := ./...
BINDIR := ./bin
# Binaries to build (paths to cmd packages)
BINS := ./cmd/oscalexport ./cmd/typestagger
GOFLAGS :=
COVERFILE := coverage.out
TESTCOVERAGE_THRESHOLD := 71
GOLANGCI_LINT := golangci-lint
SPECVERSION := v1.5.0

.PHONY: all tidy fmtcheck fmt vet lint test testcov race coverage-check build install generate version-stamp ci-local clean help

# Default target
all: tidy fmtcheck vet lint testcov build
	@echo "All done."

# Run `go mod tidy` at repo root (required because module files live at repo root)
tidy:
	@echo " > Tidying module at repo root ($(REPO_ROOT))"
	@cd $(REPO_ROOT) && go mod tidy

# Formatting check (fail if any files are unformatted)
fmtcheck:
	@echo " > Checking gofmt"
	@sh -c "test -z \"$$(gofmt -l .)\" || (echo 'gofmt -l found non-formatted files:' && gofmt -l . && exit 1)"

# Apply gofmt (destructive)
fmt:
	@echo " > Formatting files with gofmt"
	@gofmt -w .

vet:
	@echo " > Running go vet (monorepo-aware)"
	@sh -c '\
	if [ -d "$(REPO_ROOT)/go-gemara" ]; then \
	  cd $(REPO_ROOT)/go-gemara && go list ./... >/dev/null && go vet ./...; \
	elif [ -f "$(REPO_ROOT)/go.mod" ]; then \
	  cd $(REPO_ROOT) && go list ./... >/dev/null && go vet ./...; \
	else \
	  cd $(REPO_ROOT) && go list ./go-gemara/... >/dev/null && go vet ./go-gemara/...; \
	fi'




lint:
	@echo " > Running golangci-lint (monorepo-aware)"
	@sh -c '\
	if [ -d "$(REPO_ROOT)/go-gemara" ]; then \
	  cd $(REPO_ROOT)/go-gemara && go list ./... >/dev/null && $(GOLANGCI_LINT) run ./...; \
	elif [ -f "$(REPO_ROOT)/go.mod" ]; then \
	  cd $(REPO_ROOT) && go list ./... >/dev/null && $(GOLANGCI_LINT) run ./...; \
	else \
	  cd $(REPO_ROOT) && go list ./go-gemara/... >/dev/null && $(GOLANGCI_LINT) run ./go-gemara/...; \
	fi'




# Run unit tests
test:
	@echo " > Running go test (monorepo-aware)"
	@sh -c '\
	if [ -d "$(REPO_ROOT)/go-gemara" ]; then \
	  cd $(REPO_ROOT)/go-gemara && if go list ./... >/dev/null; then go test $(GOFLAGS) ./...; else echo "Unable to list packages for tests" >&2; exit 1; fi; \
	elif [ -f "$(REPO_ROOT)/go.mod" ]; then \
	  cd $(REPO_ROOT) && if go list ./... >/dev/null; then go test $(GOFLAGS) ./...; else echo "Unable to list packages for tests" >&2; exit 1; fi; \
	else \
	  cd $(REPO_ROOT) && if go list ./go-gemara/... >/dev/null; then go test $(GOFLAGS) ./go-gemara/...; else echo "Unable to list packages for tests" >&2; exit 1; fi; \
	fi'




# Run tests and write coverage
testcov:
	@echo " > Running tests with coverage (monorepo-aware)"
	@sh -c '\
	if [ -d "$(REPO_ROOT)/go-gemara" ]; then \
	  cd $(REPO_ROOT)/go-gemara && if go list ./... >/dev/null; then go test $(GOFLAGS) ./... -coverprofile=$(abspath $(COVERFILE)) -covermode=count; else echo "Unable to list packages for testcov" >&2; exit 1; fi; \
	elif [ -f "$(REPO_ROOT)/go.mod" ]; then \
	  cd $(REPO_ROOT) && if go list ./... >/dev/null; then go test $(GOFLAGS) ./... -coverprofile=$(abspath $(COVERFILE)) -covermode=count; else echo "Unable to list packages for testcov" >&2; exit 1; fi; \
	else \
	  cd $(REPO_ROOT) && if go list ./go-gemara/... >/dev/null; then go test $(GOFLAGS) ./go-gemara/... -coverprofile=$(abspath $(COVERFILE)) -covermode=count; else echo "Unable to list packages for testcov" >&2; exit 1; fi; \
	fi'
	@echo " > Coverage summary:"
	@sh -c 'if [ -f "$(abspath $(COVERFILE))" ]; then go tool cover -func=$(abspath $(COVERFILE)) | grep total; else echo "No coverage file generated" >&2; exit 1; fi'



race:
	@echo " > Running tests with race detector (monorepo-aware; will skip if module not present)"
	@sh -c '\
	if [ -d "$(REPO_ROOT)/go-gemara" ]; then \
	  cd $(REPO_ROOT)/go-gemara && if go list ./... >/dev/null 2>&1; then go test -race ./...; else echo "Skipping race: no module in go-gemara"; fi; \
	elif [ -f "$(REPO_ROOT)/go.mod" ]; then \
	  cd $(REPO_ROOT) && if go list ./... >/dev/null 2>&1; then go test -race ./...; else echo "Skipping race: module not available"; fi; \
	else \
	  cd $(REPO_ROOT) && if go list ./go-gemara/... >/dev/null 2>&1; then go test -race ./go-gemara/...; else echo "Skipping race: package not available"; fi; \
	fi'


# Check coverage threshold (requires testcov)
coverage-check:
	@echo " > Checking coverage threshold ($(TESTCOVERAGE_THRESHOLD)%)"
	@COVFILE='$(abspath $(COVERFILE))'; \
	if [ ! -r "$$COVFILE" ]; then \
	  echo "$$COVFILE not found or unreadable; run make testcov first" >&2; exit 1; \
	fi; \
	summary=$$(go tool cover -func="$$COVFILE") || { echo "Unable to read coverage profile" >&2; exit 1; }; \
	cov=$$(printf '%s\n' "$$summary" | awk '$$1 == "total:" {value=$$3; sub(/%$$/, "", value); count++; if (value !~ /^[0-9]+([.][0-9]+)?$$/) invalid=1} END {if (count != 1 || invalid) exit 1; print value}') || { echo "Unable to parse coverage total" >&2; exit 1; }; \
	if awk -v c="$$cov" -v t="$(TESTCOVERAGE_THRESHOLD)" 'BEGIN {exit (c+0 < t+0)}'; then \
	  echo "Coverage $$cov% meets threshold $(TESTCOVERAGE_THRESHOLD)%"; \
	else \
	  echo "Coverage $$cov% is below threshold $(TESTCOVERAGE_THRESHOLD)%" >&2; exit 1; \
	fi

# Build CLI binaries listed in BINS
build:
	@echo " > Building binaries to $(BINDIR)"
	@mkdir -p $(BINDIR)
	@for b in $(BINS); do \
	  bn=$$(basename $$b); \
	  echo "  - building $$b -> $(BINDIR)/$$bn"; \
	  go build -o $(BINDIR)/$$bn $$b || exit 1; \
	done

# Install package/binaries (simple wrapper)
install:
	@echo " > Installing module/binaries"
	@go install ./...

# Generate files from CUE schemas
# Generates Go types from the Gemara CUE package with stable and experimental variants
generate: version-stamp
	@echo " > Generating types from Gemara CUE package"
	@cue exp gengotypes --outfile generated_types.go github.com/gemaraproj/gemara@$(SPECVERSION)
	@go run ./cmd/typestagger generated_types.go

# Write version.go from SPECVERSION so the exported SchemaVersion cannot drift
# from the schema the types are actually generated from.
version-stamp:
	@echo " > Stamping version.go with $(SPECVERSION)"
	@printf '%s\n' \
	  '// SPDX-License-Identifier: Apache-2.0' \
	  '' \
	  'package gemara' \
	  '' \
	  '// SchemaVersion is the version of the Gemara schemas that the generated' \
	  '// types in this build are produced from.' \
	  '//' \
	  '// Generated by `make generate` from SPECVERSION in the Makefile. Do not edit.' \
	  'const SchemaVersion = "$(SPECVERSION)"' \
	  > version.go
	@gofmt -w version.go

genlocal:
	@echo " > Generating types from 'gemara' package"
	@cue exp gengotypes ../gemara:gemara
	@mv ../gemara/cue_types_gemara_gen.go generated_types.go
	@go run ./cmd/typestagger generated_types.go

# Runs the small subset used by CI for a quick local check
ci-local: fmtcheck vet lint testcov coverage-check
	@echo "CI-local checks complete"

clean:
	@echo " > Cleaning build artifacts"
	@rm -rf $(BINDIR) $(COVERFILE) *.coverprofile

oscal-export:
	@echo "  >  Generating OSCAL testdata from Gemara artifacts..."
	@mkdir -p artifacts
	@go run ./cmd/oscalexport catalog ./test-data/good-osps.yml --output ./artifacts/catalog.json
	@go run ./cmd/oscalexport guidance ./test-data/good-aigf.yaml --catalog-output ./artifacts/guidance.json --profile-output ./artifacts/profile.json
	@go run ./cmd/oscalexport evaluation ./test-data/good-evaluation-log.yaml --output ./artifacts/assessment-results.json --catalog ./test-data/good-osps.yml

help:
	@echo "make targets:"
	@echo "  all            - tidy -> fmtcheck -> vet -> lint -> testcov -> build"
	@echo "  tidy           - run 'go mod tidy' at repo root"
	@echo "  fmtcheck       - fail if formatting issues found"
	@echo "  fmt            - run gofmt -w"
	@echo "  vet            - go vet"
	@echo "  lint           - golangci-lint run ./... (needs tool installed)"
	@echo "  test           - go test"
	@echo "  testcov        - go test -coverprofile=$(COVERFILE)"
	@echo "  coverage-check - ensure coverage >= $(TESTCOVERAGE_THRESHOLD)%"
	@echo "  build          - build binaries listed in BINS -> $(BINDIR)"
	@echo "  generate       - generate Go types (stamps version.go from SPECVERSION)"
	@echo "  version-stamp  - rewrite version.go from SPECVERSION"
	@echo "  ci-local       - run quick CI-like checks (fmtcheck vet lint testcov coverage-check)"
	@echo "  clean          - remove build artifacts"
	@echo "  oscal-export    - export to OSCAL from existing Gemara test artifacts"

# TODOs / notes:
# - Consider adding staticcheck or a separate 'staticcheck' target if desired.
# - golangci-lint must be installed locally for 'lint' to succeed; CI uses the golangci-lint GitHub Action.
# - Coverage parsing uses 'awk' and should work on macOS; if you have a different shell environment, adjust accordingly.
# - If you want to add a 'vet' or 'lint' subset, add variables to configure packages.
