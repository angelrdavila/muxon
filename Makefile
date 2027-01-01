# Run from repo root. Harness module lives in harness/.
HARNESS := ./harness
MUXON    := $(HARNESS)/cmd/muxon

# Newest vX.Y.Z tag, plus the commits since it: 0.1.0 or 0.1.0-10-g3802c35.
VERSION = $(or $(patsubst v%,%,$(shell git describe --tags --match "v*")),dev)
LDFLAGS = -ldflags "-X main.version=$(VERSION)"

.PHONY: help build install muxon dev test vet fmt lint eval

help:
	@echo "Targets (from repo root):"
	@echo "  make build        - build harness/muxon binary"
	@echo "  make install      - install muxon into Go's bin folder, to run it from any directory"
	@echo "  make muxon         - go run muxon CLI (pass ARGS=...)"
	@echo "  make dev           - open the muxdev menu for project tasks (or pass ARGS=...)"
	@echo "  make test         - go test ./harness/..."
	@echo "  make vet          - go vet ./harness/..."
	@echo "  make fmt          - gofmt harness/"
	@echo "  make lint         - golangci-lint run (in harness/)"
	@echo "  make eval         - OpenCode Go basket (from repo root)"

build:
	go build $(LDFLAGS) -o harness/muxon$(shell go env GOEXE) $(MUXON)

install:
	go install $(LDFLAGS) $(MUXON)

muxon:
	go run $(LDFLAGS) $(MUXON) $(ARGS)

dev:
	go run $(HARNESS)/cmd/muxdev $(ARGS)

test:
	go test ./harness/...

vet:
	go vet ./harness/...

fmt:
	gofmt -w $(HARNESS)

lint:
	cd harness && golangci-lint run

eval:
	cd harness && go run ./cmd/muxon eval basket --matrix ../evals/matrices/opencode.yaml --tasks '../evals/tasks/*.json' --trials 1 --concurrency 2 --budget-usd 5 --trust
	cd harness && go run ./cmd/muxdev evals table latest --out .muxon/eval
