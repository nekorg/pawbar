RESVG := native/resvg/target/release/libpawbar_resvg.a
HOLD := internal/hold/pawbar-hold
TAGS ?= kittyonly,netgo
PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
CONFIG ?= $(or $(XDG_CONFIG_HOME),$(HOME)/.config)/pawbar/pawbar.yaml
# outside a git checkout (a release tarball) the VERSION file says it.
# sdk/go/v* tags are the go sdk's
VERSION ?= $(if $(wildcard .git),$(shell git describe --tags --match 'v*' --always 2>/dev/null),$(shell cat VERSION 2>/dev/null))
# extra go linker flags; not LDFLAGS, which makepkg and rpmbuild fill with C ones
GOLDFLAGS ?=
GO_LDFLAGS = -X github.com/nekorg/pawbar/cmd.version=$(VERSION) -extldflags=-Wl,-z,relro,-z,now $(GOLDFLAGS)
ARCH := $(shell uname -m)
DIST := pawbar-$(VERSION)-linux-$(ARCH)
TAG ?= $(shell git describe --tags --match 'v*' --abbrev=0 2>/dev/null)
SIGNKEY ?= 808E666A17023046!

.PHONY: all pawbar resvg hold test test-race bench-render dist packages vendored sign-release sign-packages aur copr bump install uninstall init-config clean

all: pawbar

.PHONY: check-pawxis check-staged install-hooks

check-pawxis:
	@bash scripts/check-pawxis

check-staged: check-pawxis
	@git diff --cached --check
	@bash scripts/check-staged-go

install-hooks:
	@git config --local hook.pawbar.command 'make --no-print-directory check-staged'
	@git config --local hook.pawbar.event pre-commit
	@git hook list --show-scope pre-commit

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
	$(HOLD_OBJCOPY) -R .comment -R .note.GNU-stack $@

# go doesn't track what's inside the archive, so drop a binary older than it
# or go build happily keeps the stale one
pawbar: resvg hold
	@if [ $(RESVG) -nt pawbar ] || [ $(HOLD) -nt pawbar ]; then rm -f pawbar; fi
	CGO_LDFLAGS="$(CURDIR)/$(RESVG) $(CGO_LDFLAGS)" go build -buildmode=pie -tags '$(TAGS)' -ldflags '$(GO_LDFLAGS)' -o pawbar .

test: resvg hold
	CGO_LDFLAGS="$(CURDIR)/$(RESVG) $(CGO_LDFLAGS)" go test ./...
	cd sdk/go && GOWORK=off go vet ./... && GOWORK=off go test ./...

BENCH ?= .
BENCHPKGS ?= ./internal/textrun ./internal/tui
bench-render: resvg hold
	CGO_LDFLAGS="$(CURDIR)/$(RESVG) $(CGO_LDFLAGS)" go test -tags '$(TAGS)' -run '^$$' -bench '$(BENCH)' -benchmem $(BENCHFLAGS) $(BENCHPKGS)

test-race: resvg hold
	CGO_LDFLAGS="$(CURDIR)/$(RESVG) $(CGO_LDFLAGS)" go test -race ./...
	cd sdk/go && GOWORK=off go vet ./... && GOWORK=off go test -race ./...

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

# .deb and .rpm around the dist binary, needs nfpm
NFPM ?= nfpm
GOARCH := $(subst x86_64,amd64,$(subst aarch64,arm64,$(ARCH)))
packages: dist
	for f in deb rpm; do VERSION=$(VERSION) GOARCH=$(GOARCH) $(NFPM) package -f packaging/nfpm.yaml -p $$f -t dist/ || exit 1; done
	cd dist && sha256sum pawbar-*.tar.gz pawbar_*.deb pawbar-*.rpm > SHA256SUMS

# source that builds offline: HEAD with vaxis, go and cargo deps vendored,
# cargo pointed at its copy. run after packages, it adds to dist/SHA256SUMS
SRC := pawbar-$(VERSION)
vendored:
	rm -rf dist/src && mkdir -p dist/src/$(SRC)
	git archive HEAD -- . ':!docs/public' | tar -C dist/src/$(SRC) -xf -
	mkdir -p dist/src/$(SRC)/vaxis && git -C vaxis archive $$(git rev-parse HEAD:vaxis) | tar -C dist/src/$(SRC)/vaxis -xf -
	cd dist/src/$(SRC) && GOWORK=off GOFLAGS=-mod=mod go mod vendor
	cd dist/src/$(SRC) && cargo vendor -q --locked --manifest-path native/resvg/Cargo.toml native/resvg/vendor >/dev/null
	mkdir dist/src/$(SRC)/.cargo
	printf '[source.crates-io]\nreplace-with = "vendored-sources"\n\n[source.vendored-sources]\ndirectory = "native/resvg/vendor"\n' > dist/src/$(SRC)/.cargo/config.toml
	tar -C dist/src --sort=name --mtime=@$$(git log -1 --format=%ct) --owner=0 --group=0 --numeric-owner \
		--pax-option=exthdr.name=%d/PaxHeaders/%f,delete=atime,delete=ctime -cf - $(SRC) | xz -9 -T1 > dist/$(SRC)-vendored.tar.xz
	rm -rf dist/src
	cd dist && sha256sum $(SRC)-vendored.tar.xz >> SHA256SUMS

# sign a draft release: check every asset against the sums and its build
# attestation, sign the packages in place, then re-sum and sign the sums and
# tarballs. the signed packages no longer match their attestations, those
# cover what ci built
PKGS = pawbar-*.tar.gz pawbar-*.tar.xz pawbar_*.deb pawbar-*.rpm
sign-release:
	@if [ -z "$(TAG)" ]; then echo "no tag; run make sign-release TAG=vX.Y.Z" >&2; exit 1; fi
	rm -rf dist/sign && mkdir -p dist/sign
	gh release download $(TAG) -D dist/sign
	cd dist/sign && sha256sum -c SHA256SUMS
	repo=$$(gh repo view --json nameWithOwner -q .nameWithOwner); \
	for f in $(addprefix dist/sign/,$(PKGS)); do gh attestation verify "$$f" --repo "$$repo" >/dev/null || exit 1; done
	$(MAKE) sign-packages SIGNDIR=dist/sign
	cd dist/sign && sha256sum $(PKGS) > SHA256SUMS
	for f in dist/sign/SHA256SUMS dist/sign/pawbar-*.tar.gz dist/sign/pawbar-*.tar.xz; do \
		gpg -u "$(SIGNKEY)" --yes --armor --detach-sign -o "$$f.asc" "$$f" || exit 1; \
	done
	gh release upload $(TAG) dist/sign/SHA256SUMS dist/sign/*.asc dist/sign/pawbar_*.deb dist/sign/pawbar-*.rpm --clobber

# rpmsign the .rpm files in SIGNDIR, and give each .deb what debsigs would:
# a detached signature over its three members, appended as _gpgorigin
SIGNDIR ?= dist/sign
sign-packages:
	for f in $(SIGNDIR)/pawbar-*.rpm; do \
		rpmsign --addsign --define "_openpgp_sign_id $(SIGNKEY)" "$$f" >/dev/null || exit 1; \
	done
	for f in $(SIGNDIR)/pawbar_*.deb; do \
		f=$$(realpath "$$f"); d=$$(mktemp -d); \
		(cd "$$d" && ar x "$$f" && \
			cat debian-binary control.tar.* data.tar.* | gpg -u "$(SIGNKEY)" --yes --armor --detach-sign -o _gpgorigin && \
			ar q "$$f" _gpgorigin) || exit 1; \
		rm -rf "$$d"; \
	done

# build a source rpm from the published, signed TAG and hand it to copr.
# needs copr-cli and its config (login, username, token) in pass
COPR ?= @nekorg/pawbar
COPR_PASS ?= nekorg/copr-config
copr:
	@if [ -z "$(TAG)" ]; then echo "no tag; run make copr TAG=vX.Y.Z" >&2; exit 1; fi
	rm -rf dist/copr && mkdir -p dist/copr
	gh release download $(TAG) -D dist/copr -p 'pawbar-$(TAG)-vendored.tar.xz*'
	gpg --verify dist/copr/pawbar-$(TAG)-vendored.tar.xz.asc dist/copr/pawbar-$(TAG)-vendored.tar.xz
	git show $(TAG):packaging/rpm/pawbar.spec > dist/copr/pawbar.spec
	git show $(TAG):packaging/rpm/pawbar.asc > dist/copr/pawbar.asc
	rpmbuild -bs --define "_sourcedir $(CURDIR)/dist/copr" --define "_srcrpmdir $(CURDIR)/dist/copr" dist/copr/pawbar.spec
	cfg=$$(mktemp) && pass show $(COPR_PASS) > "$$cfg" && \
		copr-cli --config "$$cfg" build $(COPR) dist/copr/pawbar-*.src.rpm; \
		e=$$?; rm -f "$$cfg"; exit $$e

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

# set VERSION, which the nix flake reads, and the rpm spec's version before
# tagging TAG; the release workflow refuses a tag that doesn't match them
bump:
	@case "$(TAG)" in v[0-9]*) ;; *) echo "run make bump TAG=vX.Y.Z" >&2; exit 1;; esac
	@if [ "$(origin TAG)" != "command line" ]; then echo "run make bump TAG=vX.Y.Z" >&2; exit 1; fi
	echo $(TAG) > VERSION
	sed -i -e 's/^\(Version:\s*\).*/\1$(TAG:v%=%)/' -e 's/^\(Release:\s*\)[0-9]*/\11/' packaging/rpm/pawbar.spec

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
