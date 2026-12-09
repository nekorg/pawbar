RESVG := native/resvg/target/release/libpawbar_resvg.a
TAGS ?= kittyonly,netgo
PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
CONFIG ?= $(HOME)/.config/pawbar/pawbar.yaml

.PHONY: all pawbar resvg test install uninstall init-config clean

all: pawbar

resvg:
	cargo build --release --manifest-path native/resvg/Cargo.toml

# go doesn't track what's inside the archive, so drop a binary older than it
# or go build happily keeps the stale one
pawbar: resvg
	@if [ $(RESVG) -nt pawbar ]; then rm -f pawbar; fi
	CGO_LDFLAGS="$(CURDIR)/$(RESVG)" go build -tags '$(TAGS)' -o pawbar .

test: resvg
	CGO_LDFLAGS="$(CURDIR)/$(RESVG)" go test ./...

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
	rm -f pawbar
	cargo clean --manifest-path native/resvg/Cargo.toml
