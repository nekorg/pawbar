---
prev:
  text: 'Install'
  link: '/docs/install'
next:
  text: 'Configuration'
  link: '/docs/configuration'
---
# Compatibility

The bar, the menus and the tooltips are panels of kitty, so pawbar works on compositors and window
managers where [kitty's panels](https://sw.kovidgoyal.net/kitty/kittens/panel/) work. Workspaces,
window titles and the detection of fullscreen windows also need support for the compositor in
pawbar itself, which exists for Hyprland, sway and i3 for now.

pawbar runs on Linux, on x86_64 and aarch64, and on [FreeBSD](#freebsd) 14 and 15, on x86_64.

## Wayland

| Compositor | Bar | Menus, tooltips | [`ws`](/docs/modules/ws), [`window`](/docs/modules/window) | [Fullscreen reveal](/docs/bar#fullscreen-reveal) |
|---|---|---|---|---|
| Hyprland | yes | yes | yes | yes |
| sway | yes | yes | yes | yes |
| niri, river, labwc, Xfce | yes | yes | no | edge always active |
| KDE Plasma | mostly | yes | no | edge always active |
| GNOME | no | no | no | no |

- kitty places its panels with the
  [layer shell protocol](https://wayland.app/protocols/wlr-layer-shell-unstable-v1#compositor-support).
  GNOME doesn't implement it, so no part of pawbar works there.
- On KDE Plasma, the bar and the menus can have the same opening and closing animations as normal
  windows.
- "Edge always active" means that pawbar can't detect fullscreen windows there. The reveal works,
  but the edge of the monitor reacts to the pointer all the time, not only while a window is
  fullscreen.

## X11

| Window manager | Bar | Tooltips | `ws`, `window` |
|---|---|---|---|
| i3 | partly | no | yes |
| Xfce | yes | yes | no |
| KDE Plasma, GNOME | yes | yes | no |
| bspwm, xmonad | no | no | no |

- On i3, the bar can only be at the top or the bottom of the monitor, and can't be transparent.
- Menus are turned off on X11, because kitty can't place them reliably there, see
  [Menus on X11](/docs/faq#menus-do-nothing-on-x11). A click that would open a menu does nothing.
- [Fullscreen reveal](/docs/bar#fullscreen-reveal) isn't available.
- bspwm and xmonad don't support the window types that kitty needs for panels.
- The backend of kitty is what counts. With `linux_display_server x11` in `kitty.conf`, this table
  also applies to a Wayland session.

## FreeBSD

The bar, the menus and most modules are the same as on Linux. These modules are different:

| Module | On FreeBSD |
|---|---|
| [`wifi`](/docs/modules/wifi) | reads the network from the kernel, NetworkManager isn't needed |
| [`battery`](/docs/modules/battery#backend) | without upower, reads the battery through ACPI |
| [`backlight`](/docs/modules/backlight#permissions) | laptop screens only, no DDC/CI for external monitors |
| [`session`](/docs/modules/session#menu-entries) | the user has to be in the group `operator` |
| [`volume`](/docs/modules/volume) | needs PulseAudio, and doesn't control the sound system of FreeBSD directly |
| [`bluetooth`](/docs/modules/bluetooth), [`powerprofiles`](/docs/modules/powerprofiles) | not available, because their services don't exist there |

I could only test pawbar in a virtual machine with sway. A battery, a backlight, a real Wi-Fi card,
Hyprland and [effects](/docs/effects) are untested on FreeBSD. Problems can be reported on
[GitHub](https://github.com/nekorg/pawbar/issues).

## kitty versions

| Feature | 0.42.2 | 0.49 | 1.0 |
|---|---|---|---|
| bar, modules, menus and tooltips | yes | yes | yes |
| [effects](/docs/effects), which also need `slangc` | no | yes | yes |
| `ripple`, `spring` and `fade`, and effects with `update()`, `[History]` or `[Pixels]` | no | [off by default](/docs/effects#persist-support) | yes |
| [double and triple clicks](/docs/mouse#double-and-triple-clicks) | no | no | yes |
| [smooth scrolling](/docs/mouse#scroll) with touchpads and high-resolution mouse wheels | no | no | yes |
| hover in the space above and below the text of the bar | no | no | yes |

Each column also applies to the versions up to the next one. kitty 1.0 isn't released yet, the
latest version is 0.51.1.

`pawbar version` shows which kitty pawbar uses, and wether effects and persist support are
available with it.
