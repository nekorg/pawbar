RESVG := native/resvg/target/release/libpawbar_resvg.a
HOLD := internal/hold/pawbar-hold
TAGS ?= kittyonly,netgo
PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
CONFIG ?= $(or $(XDG_CONFIG_HOME),$(HOME)/.config)/pawbar/pawbar.yaml

.PHONY: all pawbar resvg hold test test-race install uninstall init-config clean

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
	CGO_LDFLAGS="$(CURDIR)/$(RESVG)" go build -tags '$(TAGS)' -o pawbar .

test: resvg hold
	CGO_LDFLAGS="$(CURDIR)/$(RESVG)" go test ./...

test-race: resvg hold
	CGO_LDFLAGS="$(CURDIR)/$(RESVG)" go test -race ./...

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
	rm -f pawbar $(HOLD)
	cargo clean --manifest-path native/resvg/Cargo.toml
