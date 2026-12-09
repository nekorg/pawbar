# What is `pawbar`?

`pawbar` is a customizable status bar for GNU/Linux systems. Currently it supports wayland compositors but compatibility may be added for X.org and macOS systems.

# Installation

Currently, you have to manually compile and install `pawbar`.

## Manual
The following dependencies are required at compile time:
### Dependencies
 - `go`
 - `cargo` (rust), for the svg renderer

At runtime, external-monitor brightness additionally needs the `i2c-dev`
kernel module and access to `/dev/i2c-*`; see the
[`backlight` module](/docs/modules#permissions) for the setup.


Clone and compile `pawbar`:
```sh
git clone --recurse-submodules https://github.com/nekorg/pawbar
cd pawbar
make
```

The `kittyonly` tag drops the terminal compatibility layer, which pawbar has no
use for: it only ever runs inside a kitty it spawned itself. Building without it
still works (`make TAGS=netgo`) and is what you want if you are testing against
upstream vaxis.

A bare `go build` fails with undefined `pawbar_svg_*` references: the svg
renderer is a rust static library that `make` builds first and hands to the
linker through `CGO_LDFLAGS`.

Create a starter config (skips if one already exists) and install `pawbar` (defaults to `/usr/local/bin`; use `make PREFIX=~/.local install` for a user install):
```sh
make init-config
sudo make install
```

To uninstall later (leaves `~/.config/pawbar/` untouched):
```sh
sudo make uninstall
```

# Configuration

`pawbar` is configured using a configuration file.


Configuration file is placed at `$HOME/.config/pawbar/pawbar.yaml`

Simplest configuration file can be:
```yaml
right:
  - clock
```

It sets a right anchored `clock` module with default configuration

A useful default configuration can be:

<<< @/examples/pawbar.yaml

The config is hot-reloaded on save, and `pawbar --check` validates it
without starting the bar. See [Configuration](/docs/configuration) for
the full schema.
