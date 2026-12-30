# Getting started

pawbar is a status bar where every surface is a kitty window: the bar, the
tray menus, the calendar, the tooltips. One pawbar process drives all of them
through one kitty instance, that includes real fonts, real graphics and shader
effects without a single line of GTK.

## Requirements

| What | Supported |
|---|---|
| Compositor | Hyprland and sway: everything. i3: no menus. GNOME: not supported. Others: [Compatibility](/docs/compatibility). |
| System | Linux on x86_64 and aarch64, [FreeBSD](/docs/compatibility#freebsd) on x86_64 |
| kitty | 0.42.2+, 0.49+ for [shader effects](/docs/effects), 1.0+ for the ones that keep state |
| Libraries | glibc 2.35+ (prebuilt binaries), harfbuzz, freetype, fontconfig |

Some modules need a daemon, such as upower for `battery` or NetworkManager for
`wifi`, and show an error without it.

## Install

| System | How |
|---|---|
| Arch | `yay -S pawbar` (source) or `pawbar-bin` (prebuilt) |
| Nix | `nix run github:nekorg/pawbar` |
| Debian, Ubuntu | [`.deb`](/docs/install#debian-ubuntu) |
| FreeBSD | [tarball](/docs/install#freebsd) |
| Fedora | [`.rpm`](/docs/install#fedora) |
| openSUSE | [`.rpm`](/docs/install#opensuse) |
| Anything else | [prebuilt binary](/docs/install#prebuilt-binary) or [source](/docs/install#from-source) |

Only the AUR packages depend on kitty. [Install](/docs/install) has the flake,
optional dependencies and signatures.

## A minimal config

The first start writes an example config to `~/.config/pawbar/pawbar.yaml` if there is
none. This one is shorter:

```yaml
left:
  - ws
  - window
middle:
  - clock
right:
  - volume
  - battery
```

![A bar with workspaces and the window title on the left, the date and time in the middle, volume and battery on the right](/shots/first-bar.png)

[Modules](/docs/modules) ship with defaults, including mouse bindings:

| Module | Action | Does |
|---|---|---|
| `ws` | click | switch to that workspace |
| `volume` | scroll | change the volume |
| | click | mute |
| | right click | output menu |
| `clock` | right click | calendar |

## Overriding defaults

A shorter clock, with the full date on hover:

```yaml
middle:
  - clock:
      format: "{time:%a %H:%M}"
      states:
        hover:
          format: "{time:%A %d %B, %H:%M:%S}"
```

![The bar with a short clock](/shots/clock.png)

![The same bar with the pointer on the clock, showing the full date](/shots/clock-hover.png)

`format` and `states` work on every module. `pawbar config defaults clock`
prints a module's defaults. All keys are in [Configuration](/docs/configuration).

## Checking the config

```sh
pawbar config check
```

Prints every error with its line and column, without starting the bar, and exits 1 if there
are any.

```
pawbar.yaml:6:7: middle[0].clock: unknown key "fromat" (did you mean "format"?)
```

## Autostart

| Compositor | File | Line |
|---|---|---|
| Hyprland | `hyprland.lua` | `hl.on("hyprland.start", function() hl.exec_cmd("pawbar") end)` |
| Hyprland, older configs | `hyprland.conf` | `exec-once = pawbar` |
| sway | `config` | `exec pawbar` |
| i3 | `config` | `exec --no-startup-id pawbar` |
| niri | `config.kdl` | `spawn-at-startup "pawbar"` |

pawbar is single-instance, with a bar on every monitor by default. The
[home-manager module](/docs/install#home-manager) includes a systemd service.

## Next

- [Features](/docs/features): menus, the fullscreen reveal and more, with recordings
- [Modules](/docs/modules): the list, with options and defaults
- [Configuration](/docs/configuration): layout, styling, states, mouse bindings
- [Effects](/docs/effects): shaders, including a clock that ripples. Nobody
  needs this. I made it anyway.
- [Troubleshooting](/docs/faq): known problems and their solutions
