# Workspaces

`ws` shows the workspaces, and a click on one switches to it. It works on Hyprland, sway and i3.

![A workspace with windows, the current one, one on another monitor, an urgent one, and a special workspace](/shots/module-ws.png)

This example always shows the workspaces 1 to 5, and scrolling switches between them:

```yaml
left:
  - ws:
      persistent: [1, 2, 3, 4, 5]
      on:
        scroll-up: prev
        scroll-down: next
```

## Options

| Option | Default | What it does |
|---|---|---|
| `monitor` | `self` | the monitors whose workspaces are shown: `self`, `all`, or the name of a monitor, see [Several monitors](#several-monitors) |
| `current_only` | `false` | only shows the workspaces that are visible on a monitor |
| `persistent` | `[]` | [workspaces that are always shown](#persistent-workspaces) |
| `show` | `""` | a [condition](#hiding-workspaces) for each workspace; it's hidden while the condition is false |
| `sort` | `compositor` | the [order](#order): `compositor`, `number` or `name` |

`gap`, `separator`, `gap_hit` and `item` set the space between the workspaces and the look of
each one. They are explained in [Workspaces and tray
icons](/docs/arranging#workspaces-and-tray-icons) and [Items](/docs/styling#items).

## Placeholders

| Placeholder | Value |
|---|---|
| `{name}` | name of the workspace; for a special workspace, without `special:` |
| `{num}` | number at the start of the name, such as 1 in `1:web`, or -1 without a number |
| `{label}` | the name without this number, such as `web` in `1:web` |
| `{id}` | number of the workspace in the compositor |
| `{windows}` | how many windows are on the workspace |
| `{monitor}` | name of the monitor that the workspace is on |

If the name is only a number, `{label}` is that number.

## States

The states belong to a single workspace, so they go under `item.states`:

| State | When it's active | Default |
|---|---|---|
| `active` | the workspace has the focus | `fg: "@black"`, `bg: "@active"` |
| `visible` | the workspace is shown on a monitor, but doesn't have the focus | `fg: "@active"` |
| `urgent` | a window on the workspace asks for attention | `fg: "@black"`, `bg: "@urgent"` |
| `special` | it's a special workspace, only on Hyprland | `fg: "@active"`, `bg: "@special"` |
| `empty` | there are no windows on the workspace | |
| `occupied` | there's at least one window on the workspace | |
| `persistent` | the workspace is [persistent](#persistent-workspaces) | |

Only one workspace has the focus, even with several monitors. sway and i3 don't report their
scratchpad as a workspace, so it isn't shown.

If [effects](/docs/effects) are turned on, a workspace has a short animation when it gets the
focus. This is the `spring` effect, and `item: {effects: {spring: false}}` removes it.

## Actions

| Action | Default binding | What it does |
|---|---|---|
| `goto` | `left` | switches to the workspace under the pointer |
| `goto-here` | | moves the workspace under the pointer to the monitor with the bar, and switches to it |
| `next` | | switches to the next workspace |
| `prev` | | switches to the previous workspace |

`next` and `prev` use the workspaces that the bar shows, in the same order, after `monitor`,
`persistent`, `sort`, `current_only` and `show` have been applied. They start at the workspace
with the focus. If the focus is on another monitor, they start at the workspace that is visible
on the monitor with the bar. They stop at the last and the first one. With the argument `wrap`,
as in `next wrap`, they continue at the other end.

`goto` also moves the focus to the monitor of the workspace. For a special workspace, `goto` and
`goto-here` open or close it.

## Several monitors

| `monitor` | What the bar shows |
|---|---|
| `self` | the workspaces of its own monitor |
| `all` | the workspaces of all monitors |
| a name, such as `DP-1` | the workspaces of this monitor |

With `all`, each monitor has one workspace that is `visible` or `active`. `current_only: true`
shows only those. With `self`, it leaves the one workspace that is on the monitor.

## Persistent workspaces

Compositors remove a workspace when its last window is closed and another workspace gets the
focus. A workspace under `persistent` stays on the bar, and a click on it creates it again.

A list is for the bars on all monitors. With a mapping, each monitor has its own list:

```yaml
left:
  - ws:
      persistent:
        eDP-1: [1, 2, 3]
        HDMI-A-1: [4, 5]
```

If a workspace is already open on another monitor, it's shown there. On Hyprland, a workspace
is also shown on the monitor that a workspace rule sets for it. sway and i3 don't report such
rules, so only the list counts there:

```lua
hl.workspace_rule({ workspace = "3", monitor = "HDMI-A-1" })
```

Workspaces that are persistent in the config of Hyprland are always shown, and don't have to be
in this list.

## Hiding workspaces

`show` is a condition with the [syntax of expressions](/docs/format-strings#expressions). It can
use the placeholders and the states. This example hides empty workspaces, except for the current
one:

```yaml
left:
  - ws:
      show: "windows > 0 || states.active"
```

A missing value makes the condition false. If the result is neither true nor false, the workspace
is shown, and the error is logged once.

## Order

| `sort` | Order |
|---|---|
| `compositor` | the order of the compositor, which is by `{id}` on Hyprland, and by number and then by name on sway and i3 |
| `number` | by `{num}`, and names without a number at the end |
| `name` | by name |

With `compositor`, persistent workspaces that don't exist yet are sorted in by their number.

## Examples

Icons instead of names, from a [lookup table](/docs/format-strings#lookup-tables):

```yaml
left:
  - ws:
      format: "{maps.icons[name] ?? name}"
      maps:
        icons:
          web: "󰖟"
          code: "󰅩"
```

A right click switches between all workspaces and the visible ones, with a [user
state](/docs/styling#user-states):

```yaml
left:
  - ws:
      states:
        short: {current_only: true}
      on:
        right: {set: short}
```

The current workspace is bold on a green background, and empty ones are dimmed:

```yaml
left:
  - ws:
      item:
        states:
          active: {bg: "@good", bold: true}
          empty: {dim: true}
```

## Defaults

```yaml
format: "{name}"
cursor: pointer
current_only: false
monitor: self
persistent: []
show: ""
sort: compositor
item:
  padding: [0, 1]
  states:
    urgent: { fg: "@black", bg: "@urgent" }
    active: { fg: "@black", bg: "@active" }
    visible: { fg: "@active" }
    special: { fg: "@active", bg: "@special" }
on:
  left: goto
```
