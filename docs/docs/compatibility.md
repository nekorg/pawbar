---
prev:
  text: 'Getting Started'
  link: '/docs/getting-started'
next:
  text: 'Configuration'
  link: '/docs/configuration'
---
# Compatibility

pawbar has no toolkit and no display server code of its own\*. It's kitty
panels wearing a bar costume. So the question isn't "does pawbar run here",
it's "will kitty make panels here"\*\*.

<small>\* save for asking the display server which monitors you own, as any
civilized program ought.</small>

<small>\*\* except on macOS, where kitty makes perfectly good panels and pawbar
doesn't run anyway. Maybe someday.</small>

## Compositors and window managers

| | bar | menus, tooltips | `ws`, `window` | fullscreen reveal | tested |
|---|---|---|---|---|---|
| Hyprland | yes | yes | yes | follows fullscreen windows | yes |
| sway | yes | yes | yes | follows fullscreen windows | yes |
| niri, river, labwc, Xfce | yes | yes | no | pointer only | no |
| KDE Plasma (Wayland) | mostly | yes | no | pointer only | no |
| GNOME (Wayland) | no | no | no | no | no |
| i3 (X11) | top or bottom, no transparency | off | yes | off | yes |
| other X11 window managers | depends on the window manager | off | no | off | Xfce, in a nested X server |
| bspwm, xmonad (X11) | no | off | no | off | no |

- **no** under `ws` and `window` means there is no backend for that
  compositor yet: the module shows an error chip and the rest of the bar
  carries on.
- **pointer only**: without compositor IPC, the reveal trigger arms on any
  monitor and fires when the pointer crosses the bar's edge. see
  [`fullscreen_reveal`](/docs/configuration#fullscreen-reveal).
- **GNOME** has no layer shell, so kitty can't make panels there at all.
- **X11**: menus are off, see the [faq](/docs/faq#menus-do-nothing-on-x11).
  tooltips still try and show where the window manager allows floating panels.
- the yes/no in the bar column for anything not tested comes from kitty's own
  compatibility table.

## kitty versions

| | 0.42.2+ | 0.49+ | 1.0+ |
|---|---|---|---|
| bar, modules, menus, tooltips | yes | yes | yes |
| [shader effects](/docs/effects) (needs `slangc`) | no | yes | yes |
| effects that keep state: `update()`, `[History]`, `[Pixels]`, so `ripple`, `spring`, `fade` | no | no | yes |
| double and triple click bindings | no | no | yes |
| smooth touchpad and high resolution wheel scrolling ([`scroll`](/docs/configuration#scroll)) | no | no | yes |
| hover in the bar's top and bottom padding | no | no | yes |
