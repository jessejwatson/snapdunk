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

.PHONY: build test vet run trial trial-reset trial-install trial-headless smoke clean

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
trial: build trial-reset
	./$(BINARY) --root $(TRIAL)

trial-reset:
	rm -rf $(TRIAL) && mkdir -p $(TRIAL)/Applications $(TRIAL)/Library/Preferences
	echo "pre-existing" > $(TRIAL)/Library/Preferences/com.vendor.old.plist

## trial-install: simulate installing software into the trial folder.
## NO_INFOPLIST=1 installs a malformed app (no Info.plist) to exercise the
## invalid-bundle path.
trial-install:
	mkdir -p "$(TRIAL)/Applications/Trial.app/Contents/MacOS" $(TRIAL)/Library/LaunchDaemons
	printf '#!/bin/sh\necho trial\n' > "$(TRIAL)/Applications/Trial.app/Contents/MacOS/Trial"
	chmod 755 "$(TRIAL)/Applications/Trial.app/Contents/MacOS/Trial"
	if [ -z "$(NO_INFOPLIST)" ]; then printf '%s\n' \
	  '<?xml version="1.0" encoding="UTF-8"?>' \
	  '<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">' \
	  '<plist version="1.0"><dict>' \
	  '<key>CFBundleExecutable</key><string>Trial</string>' \
	  '<key>CFBundleIdentifier</key><string>com.vendor.trial</string>' \
	  '<key>CFBundleName</key><string>Trial</string>' \
	  '<key>CFBundlePackageType</key><string>APPL</string>' \
	  '<key>CFBundleShortVersionString</key><string>1.0</string>' \
	  '<key>CFBundleVersion</key><string>1</string>' \
	  '</dict></plist>' > "$(TRIAL)/Applications/Trial.app/Contents/Info.plist"; fi
	echo "<plist/>" > $(TRIAL)/Library/LaunchDaemons/com.vendor.trial.plist
	echo "changed" >> $(TRIAL)/Library/Preferences/com.vendor.old.plist
	echo "churn" > $(TRIAL)/Library/Preferences/com.apple.noise.plist
	touch $(TRIAL)/Applications/.DS_Store
	@echo "Simulated install done. Back in snapdunk, press Enter."

## trial-headless: the trial flow without the TUI (scan → install → scan →
## export), using the same diff/tree/plan/export code. macOS only.
TRIAL_OUT ?= /tmp/snapdunk-trial-out
trial-headless: build trial-reset
	rm -rf $(TRIAL_OUT) && mkdir -p $(TRIAL_OUT)
	./$(BINARY) snapshot --root $(TRIAL) --out $(TRIAL_OUT)/before.json.gz
	$(MAKE) --no-print-directory trial-install
	./$(BINARY) export --root $(TRIAL) --baseline $(TRIAL_OUT)/before.json.gz --mode modified \
	  --name TrialHeadless --version 0.0.1 --format pkg+dmg --out $(TRIAL_OUT)
	pkgutil --payload-files $(TRIAL_OUT)/TrialHeadless-0.0.1.pkg > $(TRIAL_OUT)/payload.txt
	grep -q 'Trial.app/Contents/MacOS/Trial' $(TRIAL_OUT)/payload.txt
	grep -q 'LaunchDaemons/com.vendor.trial.plist' $(TRIAL_OUT)/payload.txt
	grep -q 'Preferences/com.vendor.old.plist' $(TRIAL_OUT)/payload.txt
	! grep -q 'com.apple.noise.plist' $(TRIAL_OUT)/payload.txt
	hdiutil imageinfo $(TRIAL_OUT)/TrialHeadless-0.0.1.dmg > /dev/null
	@echo "trial-headless OK: $(TRIAL_OUT)"

## smoke: headless export of testdata/fixture to .pkg and .dmg (macOS only).
smoke: build
	rm -rf $(SMOKE) && mkdir -p $(SMOKE)
	./$(BINARY) export --root testdata/fixture --name Smoke --version 0.0.1 --format pkg+dmg --out $(SMOKE)
	pkgutil --payload-files $(SMOKE)/Smoke-0.0.1.pkg | grep -q 'Hello.app/Contents/MacOS/hello'
	hdiutil imageinfo $(SMOKE)/Smoke-0.0.1.dmg > /dev/null
	@echo "smoke OK: $(SMOKE)"

clean:
	rm -rf bin dist
