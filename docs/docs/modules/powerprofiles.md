# Power profiles

`powerprofiles` shows the active power profile. A left click switches to the next profile, and
a right click opens a menu with all of them. The profiles come from power-profiles-daemon, or
from tuned-ppd, which replaces it on Fedora. Neither exists on FreeBSD, so the module only works on
Linux.

![The icons for performance, balanced and power saving](/shots/module-powerprofiles.png)

This example shows the name of the profile instead of the icon while the pointer is over the
module:

```yaml
right:
  - powerprofiles:
      states:
        hover: {format: "{profile}"}
```

## Placeholders

| Placeholder | Value |
|---|---|
| `{profile}` | `performance`, `balanced` or `power-saver` |

## States

| State | When it's active | Default |
|---|---|---|
| `performance` | the profile `performance` is active | `format: "󰓅"` |
| `balanced` | the profile `balanced` is active | `format: "󰾅"` |
| `power-saver` | the profile `power-saver` is active | `format: "󰾆"` |

Exactly one of them is active at a time and sets the icon, so the `format` of the module itself
is empty by default. The module has no options.

## Actions

| Action | Default binding | What it does |
|---|---|---|
| `next` | `left` with `wrap` | switches to the next profile |
| `prev` | | switches to the previous profile |
| `menu` | `right` | opens a menu with the three profiles |

The order is `performance`, `balanced`, `power-saver`. `next` and `prev` stop at the ends of the
list. With the argument `wrap`, they continue at the other end, for example with
`scroll-up: next wrap`.

![The menu with the balanced profile selected](/shots/power-menu.png)

A profile that was changed by another program is shown right away. Some computers don't have
the profile `performance`. `next` and `prev` skip it there, and selecting it in the menu does
nothing.

## Example

The profile is shown as text, and only when it isn't `balanced`:

```yaml
right:
  - powerprofiles:
      states:
        performance: {format: "performance", fg: "@warning"}
        balanced: {format: ""}
        power-saver: {format: "power saving", fg: "@good"}
```

## Defaults

```yaml
format: ""
states:
  performance: { format: "󰓅" }
  balanced: { format: "󰾅" }
  power-saver: { format: "󰾆" }
on:
  left: next wrap
  right: menu
```
