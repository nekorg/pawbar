RESVG := native/resvg/target/release/libpawbar_resvg.a
HOLD := internal/hold/pawbar-hold
TAGS ?= kittyonly,netgo
PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
CONFIG ?= $(or $(XDG_CONFIG_HOME),$(HOME)/.config)/pawbar/pawbar.yaml
# packagers building without .git set VERSION themselves
VERSION ?= $(shell git describe --tags --always 2>/dev/null)
LDFLAGS ?=
GO_LDFLAGS = -X github.com/nekorg/pawbar/cmd.version=$(VERSION) $(LDFLAGS)
ARCH := $(shell uname -m)
DIST := pawbar-$(VERSION)-linux-$(ARCH)
TAG ?= $(shell git describe --tags --abbrev=0 2>/dev/null)
SIGNKEY ?= 808E666A17023046!

.PHONY: all pawbar resvg hold test test-race dist sign-release install uninstall init-config clean

all: pawbar

resvg:
	cargo build --release --manifest-path native/resvg/Cargo.toml

# the panel holder, embedded into pawbar. freestanding, so a cross build only
# needs a cross compiler and no libc, e.g. for arm64:
#   make HOLD_CC="clang --target=aarch64-linux-gnu -fuse-ld=lld" HOLD_OBJCOPY=llvm-objcopy
HOLD_CC ?= $(CC)
HOLD_OBJCOPY ?= objcopy
HOLD_CFLAGS ?= -Os -ffreestanding -fno-builtin -fno-asynchronous-unwind-tables -fno-unwind-tables \
	-fno-stack-protector -fno-ident -fcf-protection=none -fno-pie -no-pie -static -nostdlib \
	-Wl,--build-id=none -Wl,-z,norelro -Wl,-z,noseparate-code -Wl,--no-eh-frame-hdr -Wl,-n -s

hold: $(HOLD)

$(HOLD): native/hold/hold.c
	$(HOLD_CC) $(HOLD_CFLAGS) -Wall -Wextra -o $@ $<
	$(HOLD_OBJCOPY) -R .comment -R .note.gnu.property -R .note.GNU-stack $@

# go doesn't track what's inside the archive, so drop a binary older than it
# or go build happily keeps the stale one
pawbar: resvg hold
	@if [ $(RESVG) -nt pawbar ] || [ $(HOLD) -nt pawbar ]; then rm -f pawbar; fi
	CGO_LDFLAGS="$(CURDIR)/$(RESVG)" go build -tags '$(TAGS)' -ldflags '$(GO_LDFLAGS)' -o pawbar .

test: resvg hold
	CGO_LDFLAGS="$(CURDIR)/$(RESVG)" go test ./...

test-race: resvg hold
	CGO_LDFLAGS="$(CURDIR)/$(RESVG)" go test -race ./...

# release assets in dist/: a tarball and a bare binary for this machine's
# arch, stripped, built against go.mod alone (a local go.work is ignored)
dist:
	GOWORK=off $(MAKE) pawbar LDFLAGS="-s -w"
	rm -rf dist && mkdir -p dist/stage/$(DIST)
	cp pawbar LICENSE README.md dist/stage/$(DIST)/
	cp docs/examples/pawbar.yaml dist/stage/$(DIST)/
	tar -C dist/stage --owner=0 --group=0 --numeric-owner -czf dist/$(DIST).tar.gz $(DIST)
	cp pawbar dist/$(DIST)
	rm -rf dist/stage
	cd dist && sha256sum $(DIST) $(DIST).tar.gz > SHA256SUMS

# sign a draft release's checksums with your key, after checking the assets
# against them and against their build attestations
sign-release:
	@if [ -z "$(TAG)" ]; then echo "no tag; run make sign-release TAG=vX.Y.Z" >&2; exit 1; fi
	rm -rf dist/sign && mkdir -p dist/sign
	gh release download $(TAG) -D dist/sign
	cd dist/sign && sha256sum -c SHA256SUMS
	repo=$$(gh repo view --json nameWithOwner -q .nameWithOwner); \
	for f in dist/sign/pawbar-*; do gh attestation verify "$$f" --repo "$$repo" >/dev/null || exit 1; done
	gpg -u "$(SIGNKEY)" --armor --detach-sign -o dist/sign/SHA256SUMS.asc dist/sign/SHA256SUMS
	gh release upload $(TAG) dist/sign/SHA256SUMS.asc --clobber

# no pawbar prerequisite: sudo make install should never run cargo/go as root
install:
	@if [ ! -f pawbar ]; then echo "pawbar binary not found; run 'make' first" >&2; exit 1; fi
	install -Dm755 pawbar "$(DESTDIR)$(BINDIR)/pawbar"
	@if [ -z "$(DESTDIR)" ]; then echo "note: run 'make init-config' (without sudo) if you need a starter config"; fi

uninstall:
	rm -f "$(DESTDIR)$(BINDIR)/pawbar"

init-config:
	@if [ -e "$(CONFIG)" ]; then \
		echo "$(CONFIG) already exists, skipping"; \
	else \
		install -Dm644 docs/examples/pawbar.yaml "$(CONFIG)"; \
		echo "wrote $(CONFIG)"; \
	fi

clean:
	rm -rf pawbar $(HOLD) dist
	cargo clean --manifest-path native/resvg/Cargo.toml
