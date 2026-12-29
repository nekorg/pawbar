# Mouse, menus and tooltips

Every module can react to clicks, scrolling and hovering. The `on` option sets which mouse
button runs which action, such as muting the sound, starting a program or opening a menu.
This page also covers where menus open, the colors of menus, and tooltips.

## Bindings {#on-bindings}

A binding connects a mouse button to an action. Bindings go under `on` in a module entry:

```yaml
right:
  - volume:
      on:
        left: toggle-mute
        right: {run: "pavucontrol"}
        scroll-up: change +5
        scroll-down: change -5
```

These are the keys of `on`:

| Key | When the action runs |
|---|---|
| `left`, `right`, `middle` | on a click |
| `double-left`, `double-right`, `double-middle` | on a [double click](#double-and-triple-clicks) |
| `triple-left`, `triple-right`, `triple-middle` | on a [triple click](#double-and-triple-clicks) |
| `scroll-up`, `scroll-down`, `scroll-left`, `scroll-right` | on [scrolling](#scroll) |
| `hover` | when the pointer enters the module, see [Hover bindings](#hover-bindings) |

The action of a click runs when the button is released, and only if the pointer is still on
the same module.

### Default bindings

These modules have bindings by default. The last column lists actions that aren't bound to a
button:

| Module | Default bindings | Unbound actions |
|---|---|---|
| [`backlight`](/docs/modules/backlight) | `scroll-up: change +5`<br>`scroll-down: change -5` | |
| [`clock`](/docs/modules/clock) | `right: calendar` | |
| [`exec`](/docs/modules/exec) | | `refresh` |
| [`idleinhibitor`](/docs/modules/idleinhibitor) | `left: toggle` | |
| [`mpris`](/docs/modules/mpris) | `left: play-pause`<br>`middle: raise`<br>`right: menu` | |
| [`powerprofiles`](/docs/modules/powerprofiles) | `left: next wrap`<br>`right: menu` | `prev` |
| [`sessioncontrols`](/docs/modules/sessioncontrols) | `right: menu` | |
| [`volume`](/docs/modules/volume) | `left: toggle-mute`<br>`right: menu`<br>`scroll-up: change +5`<br>`scroll-down: change -5` | |
| [`ws`](/docs/modules/ws) | `left: goto` | `goto-here`<br>`next`<br>`prev` |

A binding in the config only replaces the default binding of the same button. The value `~`
removes a default binding. With this config, a left click on `mpris` opens the menu, a middle
click does nothing, and a right click still opens the menu:

```yaml
right:
  - mpris:
      on:
        left: menu
        middle: ~
```

The [`tray`](/docs/modules/tray) module has fixed mouse behavior:

| Button | What it does |
|---|---|
| left click | activates the icon, which usually opens the window of the program |
| middle click | runs the secondary action of the icon, if the program has one |
| right click | opens the menu of the icon |
| scrolling up or down | is sent to the program |

These can't be changed or removed. Bindings under `on` also work on the tray, and run in
addition to the fixed behavior.

### Actions

The value of a binding is the name of an action of the module, like `toggle-mute`, or a
mapping with one of these keys:

| Key | What it does |
|---|---|
| `verb: toggle-mute` | runs an action of the module, the same as `toggle-mute` without a mapping |
| `run: "pavucontrol"` | runs a command |
| `notify: "text"` | sends a desktop notification |
| `set: name` | switches a [user state](/docs/styling#user-states) on or off |
| `cycle: [a, b]` | switches between several user states: none, `a`, `b`, and then none again |

Some actions take additional keys:

| Key | Used with | What it does |
|---|---|---|
| `args: [wrap]` | `verb` | arguments of the action |
| `align: module end` | `verb`, for actions that open a menu | [position of the menu](#where-menus-open) |
| `delay: 400ms` | any action under `hover` | time between the pointer entering the module and the action |

Arguments can also be written after the name of the action. `scroll-up: next wrap` is the
same as `scroll-up: {verb: next, args: [wrap]}`. The arguments of each action are listed on
the [Modules](/docs/modules) page.

A command in `run` is split at spaces and started without a shell. For pipes, variables, or
arguments that contain spaces, `run` takes a list:

```yaml
right:
  - clock:
      on:
        left: {run: "gnome-calendar"}
        middle: {run: [sh, -c, "date | wl-copy"]}
```

A binding can also be a list of actions, which run in order:

```yaml
right:
  - volume:
      on:
        middle: [toggle-mute, {notify: "Sound toggled"}]
```

### Hover bindings

Actions under `hover` run once when the pointer enters the module. Actions that open a menu
run after a delay of `250ms`, and all other actions run immediately. `delay` changes this
time. If the pointer leaves the module before the delay is over, the action doesn't run.

Under `hover`, `set` turns the state on while the pointer is over the module, and off again when
the pointer leaves.

Changing the colors or the format of a module under the pointer doesn't need a binding. The
[`hover` state](/docs/styling#states) does that.

### Double and triple clicks

Double and triple clicks can have their own actions:

```yaml
right:
  - clock:
      on:
        left: calendar
        double-left: {run: "gnome-calendar"}
```

If a button has a double or triple click binding, its single click action runs with a delay,
because a second click could still follow. The delay is `400ms`, or the value of
[`click_interval`](https://sw.kovidgoyal.net/kitty/conf/#opt-kitty.click_interval) if it's
set in `kitty.conf` or in [`bar.kitty.overrides`](/docs/options#bar-kitty). Buttons without
double or triple click bindings have no delay.

Double and triple clicks need kitty 1.0 or newer. With an older version, these bindings do
nothing, and pawbar writes a warning to the log.

### Bindings on groups

A [group](/docs/arranging#groups) can have bindings under `on` too. They apply to the whole
group, including the space between its modules:

```yaml
right:
  - group:
      on:
        left: {run: "gnome-system-monitor"}
      modules: [cpu, ram, disk]
```

If the module under the pointer has a binding for the same button, only the binding of the
module runs. If groups are nested and several of them have a binding for the button, only the
binding of the innermost group runs.

Bindings on groups support `run`, `notify`, and `toggle-drawer` for groups with a
[drawer](/docs/arranging#drawers). `verb`, `set`, `cycle` and `delay` only work on modules.

## Menus

These modules have a menu:

| Module | Action | Content of the menu |
|---|---|---|
| `clock` | `calendar` | calendar |
| `mpris` | `menu` | media player with position and volume |
| `powerprofiles` | `menu` | power profiles |
| `sessioncontrols` | `menu` | reboot, power off, suspend, log out |
| `volume` | `menu` | audio output devices |

Tray icons and [plugins](/docs/plugins) can have menus as well. Menus aren't available
[on X11](/docs/faq#menus-do-nothing-on-x11).

A menu that was opened with a click closes on a second click on the module, on a click
outside of the menu, or with Escape. While it's open, it has the keyboard focus:

| Menu | Keys |
|---|---|
| lists | `↑` `↓` or `k` `j` select an item, Enter activates it, `→` opens a submenu, `←` closes it |
| media player | arrow keys or `h` `j` `k` `l` select a control, Tab selects the next control, Shift+Tab the previous one, Enter or Space activates it |
| calendar | arrow keys change the month, and so does the mouse wheel |

### Menus on hover

A menu opens on hover if its action is bound to `hover`:

```yaml
right:
  - mpris:
      on: {hover: menu, left: menu}
  - clock:
      on: {hover: calendar, left: calendar}
```

![The player menu opens under the pointer, changes to the calendar when the pointer moves to the clock, and closes after it leaves. After a click on the clock, the calendar stays open until a click elsewhere](/shots/menu-hover.webp)

A menu that was opened on hover doesn't have the keyboard focus. It closes `300ms` after the
pointer has left both the module and the menu. When the pointer moves to another module with
a menu under `hover`, the menu of that module opens without a delay.

A click on the module keeps the menu open if the clicked button is bound to the same menu. In
the example, that's the left button. After the click, the menu has the keyboard focus and
closes the same way as menu that was opened with a click.

The [tooltip](#tooltips) of a module isn't shown if the module has a menu under `hover`.

### Switching between menus

With `switch_on_hover`, an open menu switches to the menu of another module when the pointer
moves to that module, like in the menu bar of a desktop application. It's off by default:

```yaml
bar:
  menus:
    switch_on_hover: true
```

This applies to menus that were opened with a click, and works with every module that has a
menu bound to any button. If a module has more than one menu, pawbar uses the menu on the
button that opened the first menu. If there is no menu on that button, it uses the first menu
it finds on `left`, `right`, `middle` and `hover`, in that order.

Tray menus don't support `switch_on_hover`.

### Where menus open

By default, a menu that's opened with a click starts at the pointer, and a menu that's opened
on hover is centered on the module. `align` changes the position:

```yaml
bar:
  menus:
    align:
      click: pointer start
      hover: module center
```

The value consists of two words. The first word sets what the menu is aligned to:

| First word | Aligned to |
|---|---|
| `pointer` | the position of the pointer |
| `module` | the module; in `ws` and `tray`, the workspace or icon under the pointer |
| `bar` | the whole bar |

The second word sets which edges are aligned:

| Second word | Horizontal bar | Vertical bar |
|---|---|---|
| `start` | left edges | top edges |
| `center` | centers | centers |
| `end` | right edges | bottom edges |

![The same calendar with module start, module center and module end](/shots/menu-align.png)

A single value, such as `align: module center`, applies to both `click` and `hover`. A binding
can also have its own `align`, which is used instead of the value from `bar.menus`:

```yaml
right:
  - mpris:
      on:
        right: {verb: menu, align: module end}
```

A few details:

- A menu that doesn't fit on the monitor at its position is moved until it fits.
- A menu that was opened on hover keeps its position after a click.
- Tray menus and menus opened by `switch_on_hover` use the value of `click`.
- Submenus open next to their parent menu and aren't affected by `align`.
- With `bar` under `hover`, the menu can open far away from the module. It closes if the
  pointer takes longer than `300ms` to reach the menu.

### Menu margin

`margin` sets the minimum space between a menu or tooltip and the edges of the monitor. For
a horizontal bar, it applies to the left and right edges, and for a vertical bar to the top
and bottom edges. The value is a [length](/docs/bar#lengths-and-boxes) for both, or a mapping:

```yaml
bar:
  menus:
    margin: {menu: 0, tooltip: 8px}
```

The default is `12px` for menus and tooltips. The margin doesn't change the distance to the
bar. Menus are always directly next to the bar, and tooltips 4 pixels away from it.

### Menu panels

pawbar starts some kitty panels in advance, so that menus open faster. `target` and `max` in
`bar.menus` set how many, see [Processes and memory](/docs/how-it-works#processes-and-memory).

## Menu theme

`theme.menus` sets the colors and the spacing of menus and tooltips:

```yaml
theme:
  menus:
    bg: "#24283b"
    fg: "#c0caf5"
    padding: ["4px", "8px"]
    states:
      hover: {bg: "#7aa2f7", fg: "#1a1b26"}
```

![The session menu with the default colors, and with the theme from the example](/shots/menu-theme.png)

| Key | Default | What it does |
|---|---|---|
| `bg`, `fg` | from kitty | background and text color |
| `opacity` | from kitty | opacity of the background, from `0` to `1` |
| `bold`, `italic`, `underline`, `dim` | `false` | text attributes |
| `padding` | `0` | space between the edge of the menu and its content, as a [box](/docs/bar#lengths-and-boxes) |
| `max_width` | `"50%"` | maximum width of a list, in cells, in pixels, or as a part of the monitor from `"1%"` to `"100%"` |
| `separator.fg` | dimmed text color | color of the lines between items |
| `effects` | none | [effects](/docs/effects) over the menu |
| `states` | | colors and text attributes of items in a certain state |

These states can be set under `states`. Each of them takes `bg`, `fg`, `bold`, `italic`,
`underline` and `dim`:

| State | Default | When it's active |
|---|---|---|
| `hover` | gray background | the pointer is over the item, or the item is selected with the keyboard |
| `pressed` | blue background, or the background of `hover` if that's set | a mouse button is held down on the item |
| `disabled` | dimmed text | the item can't be used |

The progress bar in the media player has the color of the [variable](/docs/styling#variables)
`accent`. Without that variable, it has the text or background color of the `hover` state,
whichever is easier to see on the background of the menu.

Colors in `theme.menus` can't be transparent. In a color with an alpha value, such as
`"#24283b80"`, the alpha value is ignored. `opacity` makes the background transparent.

## Tooltips

A tooltip is a text that appears while the pointer rests on a module. `tooltip` takes a
[format string](/docs/format-strings) with the same placeholders as the format of the module.
`\n` starts a new line:

```yaml
right:
  - ram: {tooltip: "{used:.1f} of {total:.1f} {unit} used"}
  - clock:
      format: "{time:%H:%M}"
      tooltip: "{time:%A, %-d %B %Y}\nweek {time:%V}"
```

![The tooltip of the memory usage appears under the pointer, and changes to the tooltip of the clock](/shots/tooltip.webp)

A tooltip appears after a delay of `250ms`. If a tooltip is already open and the pointer moves
to another module, the tooltip of that module appears without a delay. A click or scrolling
hides the tooltip.

With a mapping, a tooltip can have its own delay, size and colors:

```yaml
right:
  - volume:
      tooltip:
        format: "{sink}"
        delay: 500ms
        max_width: 30
```

| Key | Default | What it does |
|---|---|---|
| `format` | none | text of the tooltip; without it, no tooltip is shown |
| `delay` | `250ms` | time until the tooltip appears |
| `max_width` | `48` | maximum width of a line of text, in cells, in pixels, or as a part of the monitor from `"1%"` to `"100%"`; longer lines are wrapped |
| `padding` | `[0, 1]` | space between the edge of the tooltip and the text, as a [box](/docs/bar#lengths-and-boxes) |
| `fg`, `bg` | from [`theme.menus`](#menu-theme) | text and background color |
| `opacity` | from [`theme.menus`](#menu-theme) | opacity of the background, from `0` to `1` |
| `effects` | from [`theme.menus`](#menu-theme) | [effects](/docs/effects) over the tooltip |

`tooltip: false` removes a tooltip that's set in the defaults or in the theme.

A tooltip can also be set in a [state](/docs/styling#states). It replaces the whole tooltip of
the module while the state is active, so `delay`, `max_width` and the other keys have to be
set again in the state.

The tooltip of a [group](/docs/arranging#groups) is shown for modules without a tooltip of
their own, and for the space between modules. Its text is fixed and can't contain
placeholders.

## Scrolling {#scroll}

`bar.scroll` sets how the bar reacts to touchpads and high-resolution mouse wheels:

```yaml
bar:
  scroll:
    step: 40
    acceleration: 1
```

| Key | Default | What it does |
|---|---|---|
| `smooth` | `true` | changes the volume and the brightness continuously while scrolling; with `false`, they change in whole steps |
| `step` | `60` | scrolling distance on a touchpad that counts as one step, in pixels |
| `momentum` | `false` | continues scrolling for a moment after the fingers are lifted from the touchpad |
| `acceleration` | `0` | increases the scrolling distance for fast movements on a touchpad; `0` turns it off |

One click of a normal mouse wheel is always one step.

`smooth` applies to the action `change` of `volume` and `backlight`, when its number has a sign.
All other actions run once per step.

With `acceleration`, the distance is multiplied by `1 + acceleration * (speed / 1000)^1.5`,
where `speed` is in pixels per second. An `acceleration` of `1` doubles the distance at 1000
pixels per second, and makes it about 3.8 times as long at 2000. Slow movements stay almost
the same.

These options need kitty 1.0 or newer. Older versions report all scrolling as clicks of a
mouse wheel.
