---
next:
  text: 'Compatibility'
  link: '/docs/compatibility'
---
# Getting started

pawbar is a status bar where every surface is a kitty window: the bar, the
tray menus, the calendar, the tooltips. One pawbar process drives all of
them through one kitty instance, so you get real fonts, real graphics and
shader effects without a single line of GTK. Nobody had to die for this,
but a couple of terminal escape codes came close.

## Requirements

| what | version | needed for |
|---|---|---|
| kitty | 0.42.2+ | everything, see [compatibility](/docs/compatibility) for what needs newer |
| harfbuzz, freetype, fontconfig | any recent | text shaping |
| go | 1.27.4+ | building |
| cargo | any recent | building the svg renderer |
| make, a C compiler | any | building |
| `slangc` | any recent | shader effects (optional) |
| `i2c-dev` | | DDC brightness on external monitors (optional, see [`backlight`](/docs/modules#permissions)) |

Modules talk to whatever already runs on your system: upower for
`battery`, NetworkManager for `wifi`, bluez for `bluetooth`, pipewire or
pulseaudio for `volume`, and so on. A module whose daemon is missing shows
an error chip and the rest of the bar carries on.

## Install

```sh
git clone --recurse-submodules https://github.com/nekorg/pawbar.git
cd pawbar
make
make init-config     # writes a starter config, skips if one exists
sudo make install    # /usr/local/bin; make PREFIX=~/.local install for a user install
```

Then add `pawbar` to your compositor's autostart. One instance covers every
monitor; a second one refuses to start.

To uninstall (leaves `~/.config/pawbar/` alone):

```sh
sudo make uninstall
```

## First config

pawbar reads `~/.config/pawbar/pawbar.yaml` (or under `$XDG_CONFIG_HOME`).
Every module ships defaults, so a bare name is a complete entry:

```yaml
right:
  - clock
```

That is a working bar. A more useful one, which is what
`make init-config` writes:

<<< @/examples/pawbar.yaml

Save the file and the bar reloads in place. To check a config without
touching the running bar:

```sh
pawbar config check
```

It prints every issue with its line, column and a "did you mean" where one
applies, and exits 1 if there were any.

## Where next

- [Compatibility](/docs/compatibility): what runs where, and which kitty
  you need.
- [Configuration](/docs/configuration): the whole schema, styling, states
  and mouse bindings.
- [Modules](/docs/modules): what each module offers.
- [Effects](/docs/effects): shaders, for when a plain bar is not enough.
- [CLI](/docs/cli): every command and flag.
- [FAQ](/docs/faq): when something looks wrong.

If it breaks, open an issue. If it purrs, tell a friend.
