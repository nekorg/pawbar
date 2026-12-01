RESVG := native/resvg/target/release/libpawbar_resvg.a
TAGS ?= kittyonly,netgo

.PHONY: all pawbar resvg test clean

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

clean:
	rm -f pawbar
	cargo clean --manifest-path native/resvg/Cargo.toml
