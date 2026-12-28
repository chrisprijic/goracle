GO_CURRENT := $(shell awk '$$1 == "toolchain" {print $$2}' go.mod)
GO_PREVIOUS := go1.26.12
GOFMT = "$(shell go env GOROOT)/bin/gofmt"
GOIMPORTS = go run golang.org/x/tools/cmd/goimports@v0.54.0
STATICCHECK = go run honnef.co/go/tools/cmd/staticcheck@v0.8.2

# The linter fixtures contain deliberately unresolved and unused imports.
IMPORT_FILES = find . \( -name .git -o -name vendor -o -path ./internal/oraclelint/testdata \) -prune -o -name '*.go' -type f

# What each foundation package may import directly, as paths inside the
# module, where . is the root package, std stands for any standard package
# and internal/* for any internal one. probe and route compile into
# production binaries, so they import almost nothing, and nothing they reach
# may import testing. deps checks each package on its own, for every CROSS
# target with and without the goracle_noprobe tag, because a file for one
# build can add an import. site is what instrumented code calls, and it
# only forwards to internal/meter, which the root package reads directly, so
# the root package never imports site. gen
# imports only the standard library, so that it can move to a module of its
# own. Only its import paths change, and docs/fast-check.md moves with it.
MODULE = github.com/chrisprijic/goracle
IMPORTS = .:std,gen,route,internal/* probe:context,internal/probehook route: \
	internal/probehook:context gen:std internal/data:std internal/protocol:std \
	site:std,internal/meter internal/meter:std,internal/protocol \
	internal/evidence:std,internal/data,internal/protocol,route \
	declarations:std,internal/ownership internal/ownership:std,internal/tool internal/tool:std \
	internal/oraclelint:std,internal/ownership,internal/protocol
DEPS_PACKAGES = $(foreach rule,$(IMPORTS),./$(firstword $(subst :, ,$(rule))))
# DEPS_AWK reads go list lines that hold a package and its imports, and
# prints each import that IMPORTS does not allow.
DEPS_AWK = BEGIN { n = split(allowed, rules, " "); for (i = 1; i <= n; i++) { split(rules[i], r, ":"); ok[r[1]] = "," r[2] "," } } \
	{ pkg = $$1 "/" == module ? "." : substr($$1, length(module) + 1); \
	for (i = 2; i <= NF; i++) { dep = $$i; std = dep !~ /^[^\/]*\./; \
	if (index(dep, module) == 1) dep = substr(dep, length(module) + 1); \
	internal = dep ~ /^internal\// && index(ok[pkg], ",internal/*,") > 0; \
	if (index(ok[pkg], "," dep ",") == 0 && !(std && index(ok[pkg], ",std,") > 0) && !internal) { print pkg " imports " $$i build; bad = 1 } } } \
	END { exit bad }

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
	@for target in $(CROSS); do for tags in '' goracle_noprobe; do \
		list="$$(GOOS=$${target%/*} GOARCH=$${target#*/} go list -tags "$$tags" \
			-f '{{.ImportPath}} {{join .Imports " "}}' $(DEPS_PACKAGES))" || exit 1; \
		echo "$$list" | awk -v allowed='$(IMPORTS)' -v module='$(MODULE)/' \
			-v build=" on $$target $$tags" '$(DEPS_AWK)' || exit 1; \
		reach="$$(GOOS=$${target%/*} GOARCH=$${target#*/} go list -tags "$$tags" -deps ./probe ./route)" || exit 1; \
		if echo "$$reach" | grep -Eq '^testing(/|$$)'; then \
			echo "probe or route reaches testing on $$target $$tags"; exit 1; fi; \
	done; done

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

# The root package can take nine minutes under the race detector on a slow CI
# machine. Go stops a package after ten by default.
race:
	go test -race -count=1 -timeout 15m ./...
	go test -race -count=1 -tags goracle_noprobe ./probe

docs:
	go doc . >/dev/null

build:
	go build ./...
