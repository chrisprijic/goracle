.PHONY: check check-supported
GO_CURRENT := $(shell awk '$$1 == "toolchain" {print $$2}' go.mod)
GO_PREVIOUS := go1.26.12

check:
	go version
	@formatter="$$(go env GOROOT)/bin/gofmt"; files="$$("$$formatter" -l .)" && \
		{ test -z "$$files" || { echo "$$files"; exit 1; }; }
	go vet ./...
	go run ./cmd/goracle lint ./examples/...
	go test -race -count=1 ./...
	go doc . >/dev/null
	go build ./...

check-supported:
	GOTOOLCHAIN=$(GO_PREVIOUS) $(MAKE) check
	GOTOOLCHAIN=$(GO_CURRENT) $(MAKE) check
