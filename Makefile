GO_CURRENT := $(shell awk '$$1 == "toolchain" {print $$2}' go.mod)
GO_PREVIOUS := go1.26.12
GOFMT = "$(shell go env GOROOT)/bin/gofmt"
GOIMPORTS = go run golang.org/x/tools/cmd/goimports@v0.54.0
STATICCHECK = go run honnef.co/go/tools/cmd/staticcheck@v0.8.2

# The linter fixtures contain deliberately unresolved and unused imports.
IMPORT_FILES = find . \( -name .git -o -name vendor -o -path ./internal/oraclelint/testdata \) -prune -o -name '*.go' -type f

# go list templates that print each package a leaf must not reach. probe and
# route compile into production binaries, so they reach the standard library
# without testing, flag or net, and internal/probehook. gen reaches the
# standard library and internal/data.
MODULE = github.com/chrisprijic/goracle
LEAF_EXTRA = {{if not (or (and .Standard (not (eq .ImportPath "testing" "flag" "net"))) (eq .ImportPath "$(MODULE)/probe" "$(MODULE)/route" "$(MODULE)/internal/probehook"))}}{{.ImportPath}}{{end}}
GEN_EXTRA = {{if not (or .Standard (eq .ImportPath "$(MODULE)/gen" "$(MODULE)/internal/data"))}}{{.ImportPath}}{{end}}

# Each platform's packages and tests must type-check, and its packages must
# link, wherever the gate runs.
CROSS = linux/amd64 windows/amd64 darwin/arm64

.PHONY: check check-supported fmt fmt-check goimports tidy vet deps cross lint test race docs build

check: fmt-check goimports tidy vet deps cross lint race docs build

check-supported:
	GOTOOLCHAIN=$(GO_PREVIOUS) $(MAKE) check
	GOTOOLCHAIN=$(GO_CURRENT) $(MAKE) check

fmt:
	$(GOFMT) -w .
	$(IMPORT_FILES) -exec $(GOIMPORTS) -w {} +

fmt-check:
	@files="$$($(GOFMT) -l .)" && \
		{ test -z "$$files" || { echo "$$files"; echo 'Run make fmt'; exit 1; }; }

goimports:
	@files="$$($(IMPORT_FILES) -exec $(GOIMPORTS) -l {} +)" && \
		{ test -z "$$files" || { echo "$$files"; echo 'Run make fmt'; exit 1; }; }

tidy:
	go mod tidy -diff

vet:
	go vet ./...

deps:
	@extra="$$(go list -deps -f '$(LEAF_EXTRA)' ./probe ./route)" && test -z "$$extra" || \
		{ echo "probe and route reach $$extra"; exit 1; }
	@extra="$$(go list -deps -f '$(GEN_EXTRA)' ./gen)" && test -z "$$extra" || \
		{ echo "gen reaches $$extra"; exit 1; }

cross:
	@for target in $(CROSS); do \
		for step in vet build; do \
			echo "GOOS=$${target%/*} GOARCH=$${target#*/} go $$step ./..."; \
			GOOS=$${target%/*} GOARCH=$${target#*/} go $$step ./... || exit 1; \
		done; \
	done

lint:
	$(STATICCHECK) ./...
	go run ./cmd/goracle lint ./...

test:
	go test -count=1 ./...

race:
	go test -race -count=1 ./...
	go test -race -count=1 -tags goracle_noprobe ./probe

docs:
	go doc . >/dev/null

build:
	go build ./...
