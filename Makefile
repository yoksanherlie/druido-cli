GO      ?= go
BIN     ?= bin/druido
VERSION ?= dev
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X github.com/yoksanherlie/druido-cli/internal/cli.Version=$(VERSION) \
	-X github.com/yoksanherlie/druido-cli/internal/cli.Commit=$(COMMIT) \
	-X github.com/yoksanherlie/druido-cli/internal/cli.Date=$(DATE)

.PHONY: all build test test-race test-integration lint fmt clean

all: lint test-race build

build:
	$(GO) build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/druido

test:
	$(GO) test ./...

test-race:
	$(GO) test -race -count=1 ./...

test-integration:
	$(GO) test -race -count=1 -v ./tests/integration/...

lint:
	$(GO) vet ./...
	@out=$$(gofmt -l cmd internal tests); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

fmt:
	gofmt -w cmd internal tests

clean:
	rm -rf bin dist
