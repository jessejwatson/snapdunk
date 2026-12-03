BINARY  := bin/snapdunk
PKG     := github.com/jessejwatson/snapdunk
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X $(PKG)/internal/version.Version=$(VERSION) \
           -X $(PKG)/internal/version.Commit=$(COMMIT) \
           -X $(PKG)/internal/version.Date=$(DATE)

# Sandbox folder for the no-sudo trial run.
TRIAL   ?= /tmp/snapdunk-trial
SMOKE   ?= /tmp/snapdunk-smoke

.PHONY: build test vet run trial trial-install smoke clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/snapdunk

test:
	go vet ./...
	go test ./...

vet:
	go vet ./...

run: build
	./$(BINARY) $(ARGS)

## trial: open the TUI against a throwaway folder (no sudo). When it says
## "Ready", run `make trial-install` in another terminal, then press Enter.
trial: build
	rm -rf $(TRIAL) && mkdir -p $(TRIAL)/Applications $(TRIAL)/Library/Preferences
	echo "pre-existing" > $(TRIAL)/Library/Preferences/com.vendor.old.plist
	./$(BINARY) --root $(TRIAL)

## trial-install: simulate installing software into the trial folder.
trial-install:
	mkdir -p "$(TRIAL)/Applications/Trial.app/Contents/MacOS" $(TRIAL)/Library/LaunchDaemons
	printf '#!/bin/sh\necho trial\n' > "$(TRIAL)/Applications/Trial.app/Contents/MacOS/Trial"
	chmod 755 "$(TRIAL)/Applications/Trial.app/Contents/MacOS/Trial"
	echo "<plist/>" > $(TRIAL)/Library/LaunchDaemons/com.vendor.trial.plist
	echo "changed" >> $(TRIAL)/Library/Preferences/com.vendor.old.plist
	echo "churn" > $(TRIAL)/Library/Preferences/com.apple.noise.plist
	touch $(TRIAL)/Applications/.DS_Store
	@echo "Simulated install done. Back in snapdunk, press Enter."

## smoke: headless export of testdata/fixture to .pkg and .dmg (macOS only).
smoke: build
	rm -rf $(SMOKE) && mkdir -p $(SMOKE)
	./$(BINARY) export --root testdata/fixture --name Smoke --version 0.0.1 --format pkg+dmg --out $(SMOKE)
	pkgutil --payload-files $(SMOKE)/Smoke-0.0.1.pkg | grep -q 'Hello.app/Contents/MacOS/hello'
	hdiutil imageinfo $(SMOKE)/Smoke-0.0.1.dmg > /dev/null
	@echo "smoke OK: $(SMOKE)"

clean:
	rm -rf bin dist
