PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
MANDIR ?= $(PREFIX)/share/man
TAGS ?= kittyonly,netgo
VERSION ?= $(if $(wildcard .git),$(shell git describe --tags --match 'v*' --always 2>/dev/null),$(shell cat VERSION))
GOLDFLAGS ?=
TESTFLAGS ?=

RESVG := native/resvg/target/release/libpawbar_resvg.a
HOLD := internal/hold/pawbar-hold
export CGO_LDFLAGS := $(CURDIR)/$(RESVG) $(CGO_LDFLAGS)

.PHONY: pawbar native test install uninstall clean

pawbar: native
	@if [ $(RESVG) -nt pawbar ] || [ $(HOLD) -nt pawbar ]; then rm -f pawbar; fi
	go build -buildmode=pie -tags '$(TAGS)' -ldflags '-X github.com/nekorg/pawbar/cmd.version=$(VERSION) -extldflags=-Wl,-z,relro,-z,now $(GOLDFLAGS)' -o pawbar .

native:
	$(MAKE) -C native

test: native
	go test -tags dev $(TESTFLAGS) ./...
	cd sdk/go && GOWORK=off go vet ./... && GOWORK=off go test $(TESTFLAGS) ./...

install:
	@[ -f pawbar ] || { echo "no pawbar binary, run make first" >&2; exit 1; }
	install -d "$(DESTDIR)$(BINDIR)" "$(DESTDIR)$(MANDIR)/man1"
	install -m755 pawbar "$(DESTDIR)$(BINDIR)/pawbar"
	install -m644 packaging/pawbar.1 "$(DESTDIR)$(MANDIR)/man1/pawbar.1"

uninstall:
	rm -f "$(DESTDIR)$(BINDIR)/pawbar" "$(DESTDIR)$(MANDIR)/man1/pawbar.1"

clean:
	rm -rf pawbar dist
	$(MAKE) -C native clean
