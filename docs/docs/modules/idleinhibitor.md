# Idle inhibitor

`idleinhibitor` is a button that keeps the system awake. While it's on, the screen isn't
locked or turned off after some time without input, for example during a long video or a
presentation. A left click turns it on and off.

![The icon while the button is off, and while it's on](/shots/module-idleinhibitor.png)

```yaml
right:
  - idleinhibitor
```

It only affects what happens after a time without input. Locking the screen or suspending the
system by hand still works, and so does closing the lid.

## States

| State | When it's active | Default |
|---|---|---|
| `inhibiting` | the button is on | `format: "󰛑"` |

The module has no options and no placeholders.

## Actions

| Action | Default binding | What it does |
|---|---|---|
| `toggle` | `left` | turns the button on or off |

The button is off when pawbar starts. Quitting pawbar turns it off, and so can a change to the
config. With an `id` in the entry, it stays on, see [Hot
reload](/docs/configuration#hot-reload).

On a system with several monitors, each bar has its own button. The system stays awake as long
as one of them is on.

## Requirements

The module uses the interface `org.freedesktop.portal.Inhibit` of xdg-desktop-portal, and the
portal backend of the desktop has to implement it:

| Desktop | |
|---|---|
| GNOME, KDE Plasma | works |
| Hyprland | works with `xdg-desktop-portal-gtk` and hypridle, unless hypridle has `ignore_dbus_inhibit = true` |
| sway | doesn't work, because the portal configuration of sway turns this interface off |

If the portal refuses the request, the icon doesn't change, and the reason is in the log.

## Example

The button is highlighted while it's on, and has a text:

```yaml
right:
  - idleinhibitor:
      id: awake
      states:
        inhibiting: {format: "󰛑 awake", fg: "@warning"}
```

## Defaults

```yaml
format: "󰛐"
states:
  inhibiting: { format: "󰛑" }
on:
  left: toggle
```
