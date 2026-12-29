# Tray

`tray` shows the tray icons of running programs, such as chat programs or a sync client. It
supports programs that use StatusNotifierItem, and their menus.

![Three tray icons](/shots/module-tray.png)

This example has more space between the icons, and none around them:

```yaml
right:
  - tray:
      gap: 2
      item: {padding: 0}
```

A program without an icon is shown with its name. The icons are sorted by the kind of program,
and then by name.

## Options

| Option | Default | What it does |
|---|---|---|
| `fit` | `drawing` | [how the size of an icon is calculated](#icon-size): `drawing` or `canvas` |

`gap`, `separator`, `gap_hit` and `item` set the space between the icons and their look. They
are explained in [Workspaces and tray icons](/docs/arranging#workspaces-and-tray-icons) and
[Items](/docs/styling#items). The module has no placeholders, states or actions.

## Mouse

| Button | What it does |
|---|---|
| left click | activates the icon, which usually opens the window of the program |
| middle click | runs the secondary action of the icon, if the program has one |
| right click | opens the menu of the icon |
| scrolling up or down | is sent to the program |

This can't be changed. Bindings under `on` also work, and run in addition.

![The menu of a tray icon with a submenu](/shots/tray-menu.png)

The menu has the content from the program, and the look of the [menus of
pawbar](/docs/mouse#menu-theme).

## Icon size

An icon is as high as one row of the bar, without the padding from `item.padding`. A larger
padding makes the icons smaller. Icons from an icon theme are requested in the resulting size,
and images that the program sends itself are scaled to it.

Many icons have a transparent border, and it's not equally wide in all of them:

| `fit` | What it does |
|---|---|
| `drawing` | ignores the border, so all icons look about the same size |
| `canvas` | keeps the border, so the icons have the size that their author intended |

With `drawing`, all outer pixels with an alpha of 16 or less, out of 255, are part of the border.

An icon is 2 columns wide. With `drawing`, a wide icon can take up to 3 columns.

If a program adds a badge to its icon, for example for new messages, the visible part gets
larger. pawbar keeps the smallest size that it has seen for each icon and scales by that, so the
rest of the icon doesn't shrink. The badge uses the free space next to it, and is cut off where
there isn't enough. This is the icon of Discord without and with unread messages:

![The Discord icon keeps its size when it gets a red dot](/shots/tray-badge.png)

## Example

The icons are in a [drawer](/docs/arranging#drawers), and appear when the pointer is over the
clock:

```yaml
right:
  - group:
      drawer: {leader: last}
      modules: [tray, clock]
```

## Defaults

```yaml
cursor: pointer
gap: 1
fit: drawing
item: {padding: "2px"}
```
