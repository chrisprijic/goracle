GO_CURRENT := $(shell awk '$$1 == "toolchain" {print $$2}' go.mod)
GO_PREVIOUS := go1.26.12
GOFMT = "$(shell go env GOROOT)/bin/gofmt"
GOIMPORTS = go run golang.org/x/tools/cmd/goimports@v0.54.0
STATICCHECK = go run honnef.co/go/tools/cmd/staticcheck@v0.8.2

# The linter fixtures contain deliberately unresolved and unused imports.
IMPORT_FILES = find . \( -name .git -o -name vendor -o -path ./internal/oraclelint/testdata \) -prune -o -name '*.go' -type f

.PHONY: check check-supported selftest fmt fmt-check goimports tidy vet lint test race docs build

check: fmt-check goimports tidy vet lint race docs build

check-supported:
	GOTOOLCHAIN=$(GO_PREVIOUS) $(MAKE) check
	GOTOOLCHAIN=$(GO_CURRENT) $(MAKE) check

BASE ?= origin/main
selftest:
	bash internal/selfcheck/run.sh "$(BASE)"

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

lint:
	$(STATICCHECK) ./...
	go run ./cmd/goracle lint ./...

test:
	go test -count=1 ./...

race:
	go test -race -count=1 ./...

docs:
	go doc . >/dev/null

build:
	go build ./...
