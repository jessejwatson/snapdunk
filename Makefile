BINARY  := bin/snapdunk
PKG     := github.com/OWNER/snapdunk
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X $(PKG)/internal/version.Version=$(VERSION) \
           -X $(PKG)/internal/version.Commit=$(COMMIT) \
           -X $(PKG)/internal/version.Date=$(DATE)

.PHONY: build test vet run clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/snapdunk

test:
	go vet ./...
	go test ./...

vet:
	go vet ./...

run: build
	./$(BINARY) $(ARGS)

clean:
	rm -rf bin dist
