# Window title

`window` shows the program and the title of the current window. It works on Hyprland, sway and
i3.

![The class of a window on a colored background, and its title](/shots/module-window.png)

This example only shows the title, and a text when there's no window:

```yaml
left:
  - window:
      format: "{title~}"
      states:
        empty: {format: "[dim]Desktop[/]"}
```

## Options

| Option | Default | What it does |
|---|---|---|
| `monitor` | `self` | the window to show: `self`, `focused`, or the name of a monitor |

| `monitor` | What the module shows |
|---|---|
| `self` | the window that was last used on the monitor with the bar |
| `focused` | the window that has the focus, on any monitor |
| `DP-1` | the window that was last used on the monitor with this name |

With `self`, the title stays when the focus moves to another monitor. With `focused`, the bars
on all monitors show the same window.

## Placeholders

| Placeholder | Value |
|---|---|
| `{title}` | title of the window |
| `{class}` | class of the window, which is usually the name of the program; on sway, the `app_id` |
| `{initial_title}` | title that the window had when it was opened, only on Hyprland |
| `{initial_class}` | class that the window had when it was opened, only on Hyprland |
| `{workspace}` | name of the workspace that the window is on |
| `{pid}` | process ID of the program, on Hyprland and sway |
| `{xwayland}` | `true` for an X11 window that runs through Xwayland |

Where a placeholder isn't supported, it's empty, and `{pid}` is 0.

The `~` in `{title~}` makes the title shorter when the bar is full, see [Elastic
text](/docs/format-strings#elastic-text).

## States

| State | When it's active | Default |
|---|---|---|
| `empty` | there's no window | `format: ""` |
| `floating` | the window is floating | |
| `fullscreen` | the window is in fullscreen; a maximized window doesn't count | |
| `pinned` | the window is pinned; on sway and i3, sticky | |
| `grouped` | the window is in a group; on sway and i3, in a tabbed or stacked container | |

## Examples

A long title is cut in the middle, and the text is italic for floating windows:

```yaml
left:
  - window:
      format: "{class} [dim]{title~,middle}[/]"
      states:
        floating: {italic: true}
```

An icon for each program, from a [lookup table](/docs/format-strings#lookup-tables). The icon
after `??` is for all other programs:

```yaml
left:
  - window:
      format: "{maps.icons[class] ?? '󰖯'} {title~}"
      maps:
        icons:
          kitty: "󰄛"
          firefox: "󰈹"
```

## Defaults

```yaml
format: "[@black on @cool] {class} [/] {title~}"
monitor: self
states:
  empty: { format: "" }
```
