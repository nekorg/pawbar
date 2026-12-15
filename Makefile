RESVG := native/resvg/target/release/libpawbar_resvg.a
HOLD := internal/hold/pawbar-hold
TAGS ?= kittyonly,netgo
PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
CONFIG ?= $(or $(XDG_CONFIG_HOME),$(HOME)/.config)/pawbar/pawbar.yaml
# packagers building without .git set VERSION themselves
VERSION ?= $(shell git describe --tags --always 2>/dev/null)
# extra go linker flags; not LDFLAGS, which makepkg and rpmbuild fill with C ones
GOLDFLAGS ?=
GO_LDFLAGS = -X github.com/nekorg/pawbar/cmd.version=$(VERSION) -extldflags=-Wl,-z,relro,-z,now $(GOLDFLAGS)
ARCH := $(shell uname -m)
DIST := pawbar-$(VERSION)-linux-$(ARCH)
TAG ?= $(shell git describe --tags --abbrev=0 2>/dev/null)
SIGNKEY ?= 808E666A17023046!

.PHONY: all pawbar resvg hold test test-race dist sign-release aur bump install uninstall init-config clean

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
	CGO_LDFLAGS="$(CURDIR)/$(RESVG) $(CGO_LDFLAGS)" go build -buildmode=pie -tags '$(TAGS)' -ldflags '$(GO_LDFLAGS)' -o pawbar .

test: resvg hold
	CGO_LDFLAGS="$(CURDIR)/$(RESVG) $(CGO_LDFLAGS)" go test ./...

test-race: resvg hold
	CGO_LDFLAGS="$(CURDIR)/$(RESVG) $(CGO_LDFLAGS)" go test -race ./...

# release tarball in dist/ for this machine's arch, stripped, built against
# go.mod alone (a local go.work is ignored)
dist:
	GOWORK=off $(MAKE) pawbar GOLDFLAGS="-s -w"
	rm -rf dist && mkdir -p dist/stage/$(DIST)
	cp pawbar LICENSE README.md dist/stage/$(DIST)/
	cp docs/examples/pawbar.yaml dist/stage/$(DIST)/
	tar -C dist/stage --owner=0 --group=0 --numeric-owner -czf dist/$(DIST).tar.gz $(DIST)
	rm -rf dist/stage
	cd dist && sha256sum $(DIST).tar.gz > SHA256SUMS

# sign a draft release's checksums and tarballs with your key, after checking
# the tarballs against both the sums and their build attestations
sign-release:
	@if [ -z "$(TAG)" ]; then echo "no tag; run make sign-release TAG=vX.Y.Z" >&2; exit 1; fi
	rm -rf dist/sign && mkdir -p dist/sign
	gh release download $(TAG) -D dist/sign
	cd dist/sign && sha256sum -c SHA256SUMS
	repo=$$(gh repo view --json nameWithOwner -q .nameWithOwner); \
	for f in dist/sign/pawbar-*.tar.gz; do gh attestation verify "$$f" --repo "$$repo" >/dev/null || exit 1; done
	for f in dist/sign/SHA256SUMS dist/sign/pawbar-*.tar.gz; do \
		gpg -u "$(SIGNKEY)" --yes --armor --detach-sign -o "$$f.asc" "$$f" || exit 1; \
	done
	gh release upload $(TAG) dist/sign/*.asc --clobber

# bump the AUR packages to TAG and stage a signed commit for each in
# dist/aur/<pkg>; pushing them is up to you
AUR_PKGS := pawbar pawbar-bin
aur:
	@if [ -z "$(TAG)" ]; then echo "no tag; run make aur TAG=vX.Y.Z" >&2; exit 1; fi
	set -e; ver=$$(echo $(TAG) | sed 's/^v//'); \
	sums=$$(gh release download $(TAG) -p SHA256SUMS -O -); \
	for p in $(AUR_PKGS); do \
		sed -i "s/^pkgver=.*/pkgver=$$ver/; s/^pkgrel=.*/pkgrel=1/" packaging/aur/$$p/PKGBUILD; \
	done; \
	for a in x86_64 aarch64; do \
		h=$$(echo "$$sums" | awk -v f="pawbar-$(TAG)-linux-$$a.tar.gz" '$$2 == f { print $$1 }'); \
		[ -n "$$h" ] || { echo "no $$a tarball in SHA256SUMS" >&2; exit 1; }; \
		sed -i "s/^sha256sums_$$a=.*/sha256sums_$$a=('$$h' 'SKIP')/" packaging/aur/pawbar-bin/PKGBUILD; \
	done; \
	for p in $(AUR_PKGS); do \
		(cd packaging/aur/$$p && makepkg --printsrcinfo > .SRCINFO); \
		d=dist/aur/$$p; rm -rf $$d; \
		git clone -q ssh://aur@aur.archlinux.org/$$p.git $$d; \
		git -C $$d checkout -q -B master; \
		cp packaging/aur/$$p/PKGBUILD packaging/aur/$$p/.SRCINFO $$d/; \
		git -C $$d add PKGBUILD .SRCINFO; \
		git -C $$d commit -q -S"$(SIGNKEY)" -m "chore: update to $$ver"; \
		echo "staged $$d, push with: git -C $$d push origin master"; \
	done

# set VERSION, which the nix flake reads, before tagging TAG; the release
# workflow refuses a tag that doesn't match it
bump:
	@case "$(TAG)" in v[0-9]*) ;; *) echo "run make bump TAG=vX.Y.Z" >&2; exit 1;; esac
	@if [ "$(origin TAG)" != "command line" ]; then echo "run make bump TAG=vX.Y.Z" >&2; exit 1; fi
	echo $(TAG) > VERSION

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
