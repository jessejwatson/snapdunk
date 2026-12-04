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

.PHONY: build test vet run trial trial-reset trial-install trial-headless smoke formula clean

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
	rm -rf $(TRIAL) && mkdir -p $(TRIAL)/Applications $(TRIAL)/Library/Preferences $(TRIAL)/Users/trialuser
	echo "pre-existing" > $(TRIAL)/Library/Preferences/com.vendor.old.plist

## trial-install: simulate installing software into the trial folder.
## NO_INFOPLIST=1 installs a malformed app (no Info.plist) to exercise the
## invalid-bundle path.
trial-install:
	mkdir -p "$(TRIAL)/Applications/Trial.app/Contents/MacOS" $(TRIAL)/Library/LaunchDaemons $(TRIAL)/Users/trialuser/Desktop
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
	echo "trial note" > $(TRIAL)/Users/trialuser/Desktop/note.txt
	# Home noise that the default ~/ exclusions drop (applied to <root>/Users/*).
	mkdir -p $(TRIAL)/Users/trialuser/Library/Caches/com.vendor.trial $(TRIAL)/Users/trialuser/src/app/node_modules/dep
	echo "cache" > $(TRIAL)/Users/trialuser/Library/Caches/com.vendor.trial/cache.db
	echo "dep" > $(TRIAL)/Users/trialuser/src/app/node_modules/dep/index.js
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
	# User home files: staged for the postinstall, never at /Users/<name> in the pkg.
	grep -q 'Library/Application Support/snapdunk/com.snapdunk.trialheadless/userhome/Desktop/note.txt' $(TRIAL_OUT)/payload.txt
	! grep -q 'Users/trialuser' $(TRIAL_OUT)/payload.txt
	# Home exclusions apply inside --root: no caches, no node_modules.
	! grep -q 'userhome/Library/Caches' $(TRIAL_OUT)/payload.txt
	! grep -q 'node_modules' $(TRIAL_OUT)/payload.txt
	pkgutil --expand $(TRIAL_OUT)/TrialHeadless-0.0.1.pkg $(TRIAL_OUT)/expanded
	# Scripts is a folder or a gzipped cpio archive depending on the macOS version.
	set -e; for s in $(TRIAL_OUT)/expanded/*.pkg/Scripts; do \
	  if [ -d "$$s" ]; then ls "$$s"; else gzip -dc "$$s" | cpio -it 2>/dev/null; fi; \
	done > $(TRIAL_OUT)/scripts.txt
	grep -qx '\(\./\)\{0,1\}postinstall' $(TRIAL_OUT)/scripts.txt
	grep -qx '\(\./\)\{0,1\}preinstall' $(TRIAL_OUT)/scripts.txt
	# Current user only (the default): no deferred-delivery daemon.
	! grep -q 'snapdunk/com.snapdunk.trialheadless/deliver.sh' $(TRIAL_OUT)/payload.txt
	# Current user + defer: deliver.sh and the daemon plist ship next to userhome/.
	./$(BINARY) export --root $(TRIAL) --baseline $(TRIAL_OUT)/before.json.gz --mode modified \
	  --name TrialHeadlessDefer --version 0.0.1 --format pkg --user-home current,defer --out $(TRIAL_OUT)
	pkgutil --payload-files $(TRIAL_OUT)/TrialHeadlessDefer-0.0.1.pkg > $(TRIAL_OUT)/payload-defer.txt
	grep -q 'snapdunk/com.snapdunk.trialheadlessdefer/userhome/Desktop/note.txt' $(TRIAL_OUT)/payload-defer.txt
	grep -q 'snapdunk/com.snapdunk.trialheadlessdefer/deliver.sh' $(TRIAL_OUT)/payload-defer.txt
	grep -q 'snapdunk/com.snapdunk.trialheadlessdefer/com.snapdunk.com.snapdunk.trialheadlessdefer.deliver.plist' $(TRIAL_OUT)/payload-defer.txt
	! grep -q 'LaunchDaemons/com.snapdunk' $(TRIAL_OUT)/payload-defer.txt
	# The .dmg keeps /Users paths (for Jamf FEU/FUT).
	hdiutil imageinfo $(TRIAL_OUT)/TrialHeadless-0.0.1.dmg > /dev/null
	# Unreadable folders: warning on stderr, exit 0; --strict exits 2.
	# (Skipped as root, which can read chmod 000 folders.)
	if [ "$$(id -u)" != 0 ]; then \
	  mkdir -p $(TRIAL)/Users/trialuser/Locked && chmod 000 $(TRIAL)/Users/trialuser/Locked; \
	  ./$(BINARY) snapshot --root $(TRIAL) --out $(TRIAL_OUT)/locked.json.gz 2> $(TRIAL_OUT)/locked.err; rc=$$?; \
	  ./$(BINARY) snapshot --root $(TRIAL) --out $(TRIAL_OUT)/locked.json.gz --strict 2>/dev/null; src=$$?; \
	  chmod 755 $(TRIAL)/Users/trialuser/Locked; \
	  test $$rc = 0 && test $$src = 2 && grep -q 'Users/trialuser/Locked' $(TRIAL_OUT)/locked.err; \
	fi
	@echo "trial-headless OK: $(TRIAL_OUT)"

## smoke: headless export of testdata/fixture to .pkg and .dmg (macOS only).
smoke: build
	rm -rf $(SMOKE) && mkdir -p $(SMOKE)
	./$(BINARY) export --root testdata/fixture --name Smoke --version 0.0.1 --format pkg+dmg --out $(SMOKE)
	pkgutil --payload-files $(SMOKE)/Smoke-0.0.1.pkg | grep -q 'Hello.app/Contents/MacOS/hello'
	hdiutil imageinfo $(SMOKE)/Smoke-0.0.1.dmg > /dev/null
	@echo "smoke OK: $(SMOKE)"

## formula: render the Homebrew formula for a tag that is on GitHub.
##   make formula VERSION=v0.1.0
## Downloads GitHub's tag tarball, computes its sha256 and writes
## dist/snapdunk.rb (also printed). Copy it to Formula/snapdunk.rb in
## github.com/jessejwatson/homebrew-tap. Passing SHA256=<hex> skips the
## download (for testing the template offline).
REPO_URL         := https://github.com/jessejwatson/snapdunk
FORMULA_TEMPLATE := packaging/homebrew/snapdunk.rb
TARBALL           = dist/snapdunk-$(VERSION).tar.gz
formula:
	@case "$(origin VERSION)" in "command line"|environment) ;; \
	  *) echo "usage: make formula VERSION=vX.Y.Z" >&2; exit 2;; esac
	@case "$(VERSION)" in v[0-9]*.[0-9]*) ;; \
	  *) echo "error: VERSION must be a release tag like v0.1.0 (got '$(VERSION)')" >&2; exit 2;; esac
	@mkdir -p dist
	@set -e; \
	url="$(REPO_URL)/archive/refs/tags/$(VERSION).tar.gz"; \
	sha="$(SHA256)"; \
	if [ -z "$$sha" ]; then \
	  echo "Downloading $$url" >&2; \
	  code=$$(curl -sSL --retry 2 -o "$(TARBALL)" -w '%{http_code}' "$$url") || code=failed; \
	  if [ "$$code" = 404 ]; then \
	    echo "error: $$url returned 404: tag $(VERSION) not mirrored to GitHub yet (or the mirror is private)." >&2; \
	    echo "       Push the tag to Forgejo, wait for the push mirror to sync, then retry." >&2; \
	    rm -f "$(TARBALL)"; exit 1; \
	  elif [ "$$code" != 200 ]; then \
	    echo "error: could not download $$url (HTTP $$code)" >&2; \
	    rm -f "$(TARBALL)"; exit 1; \
	  fi; \
	  if command -v shasum >/dev/null; then sha=$$(shasum -a 256 "$(TARBALL)" | cut -d' ' -f1); \
	  else sha=$$(sha256sum "$(TARBALL)" | cut -d' ' -f1); fi; \
	fi; \
	case "$$sha" in *[!0-9a-f]*|"") echo "error: bad sha256 '$$sha'" >&2; exit 1;; esac; \
	[ $${#sha} -eq 64 ] || { echo "error: sha256 must be 64 hex characters" >&2; exit 1; }; \
	sed -n '/^class Snapdunk/,$$p' $(FORMULA_TEMPLATE) | \
	  sed -e "s|@@TAG@@|$(VERSION)|g" -e "s|@@SHA256@@|$$sha|g" > dist/snapdunk.rb; \
	cat dist/snapdunk.rb; \
	echo "wrote dist/snapdunk.rb ($(VERSION), sha256 $$sha)" >&2

clean:
	rm -rf bin dist
