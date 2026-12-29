# Features

This page shows the main features of pawbar, most of them with a picture or a recording, a short
config, and a link to the page with all options. The list of modules is under
[Modules](/docs/modules), and complete configs are under [Examples](/docs/examples).

![A floating bar with workspaces, the current song, tray icons, volume, battery and clock on a desktop at dusk. The session menu, the player menu and the calendar are open below it](/shots/hero.webp)

The picture shows three menus next to each other. On the bar, one menu is open at a time.
The three parts of the bar are explained in
[Floating segments](/docs/arranging#floating-segments).

## Menus

### Media player

A right click on [`mpris`](/docs/modules/mpris) opens a menu with the cover, a seek bar, the
volume and the other running players. While the seek bar is dragged, moving the pointer up or
down slows the seeking to a half, a quarter or a tenth of the speed, which makes it possible to
find an exact second in a long video.

![The player menu opens, and the seek bar is dragged. After the pointer moves down, the position changes at half the speed](/shots/player-seek.webp)

A player can be pinned in the menu, so that the bar shows it even while another one is playing.

More: [Player menu](/docs/modules/mpris#player-menu)

### Calendar, sound, tray and session

[`clock`](/docs/modules/clock), [`volume`](/docs/modules/volume),
[`tray`](/docs/modules/tray), [`sessioncontrols`](/docs/modules/sessioncontrols) and
[`powerprofiles`](/docs/modules/powerprofiles) also have menus, which open with a right click.
Tray menus have the content from the program, and the same colors as all other menus.

![The calendar, the list of audio outputs, the menu of a tray icon with a submenu, and the session menu](/shots/menus.png)

More: [Menus](/docs/mouse#menus), [Menu theme](/docs/mouse#menu-theme)

### Menus on hover

Menus can also open on hover, and switch when the pointer moves to another module:

```yaml
right:
  - mpris:
      on: {hover: menu, left: menu}
  - clock:
      on: {hover: calendar, left: calendar}
```

![The player menu opens under the pointer, changes to the calendar when the pointer moves to the clock, and closes after it leaves. After a click on the clock, the calendar stays open until a click elsewhere](/shots/menu-hover.webp)

More: [Menus on hover](/docs/mouse#menus-on-hover)

## Layout

### Fullscreen reveal

With `fullscreen_reveal`, the bar appears over a fullscreen window when the pointer stays at the
edge of the monitor. It isn't available on X11. The animation needs `shaders`:

```yaml
bar:
  shaders: true
  fullscreen_reveal: true
```

![The pointer reaches the top of a fullscreen window, the bar drops down over it, and goes away again once the pointer leaves](/shots/fullscreen-reveal.webp)

More: [Fullscreen reveal](/docs/bar#fullscreen-reveal)

### Drawers

A drawer is a group that only shows one of its modules. The others appear on hover:

```yaml
right:
  - group:
      drawer: {leader: last}
      modules: [locale, disk, ram]
```

![The pointer moves onto the memory usage, the locale and the disk usage appear next to it, and disappear after the pointer leaves](/shots/drawer.webp)

More: [Drawers](/docs/arranging#drawers)

### Shorter text on a full bar

A `~` after a placeholder makes its text shorter when the modules don't fit on the bar. A module
can also have several formats, from the longest to the shortest, and the bar shows the first one
that fits:

```yaml
middle:
  - window: {format: "{title~}"}
right:
  - volume: {format: ["{icon} {percent}%", "{icon}"]}
```

![The same three modules on a wide, a narrower and a very narrow bar, with less text each time](/shots/format-compact.png)

More: [Elastic text](/docs/format-strings#elastic-text),
[Compact formats](/docs/format-strings#compact-formats)

### A different bar on each monitor

By default, every monitor has a bar with the same modules. `outputs` changes the modules, the
size or the theme for a single monitor:

```yaml
right: [volume, battery, clock]
outputs:
  HDMI-A-1:
    bar:
      layout: {height: 40px}
    right: [clock]
```

More: [Per-output overrides](/docs/bar#per-output-overrides)

## Modules

### Formats that change on a click

A state is a set of options that is only active at certain times. Here, a left click turns the
state `full` on and off, which changes the format of the clock:

```yaml
right:
  - clock:
      format: "{time:%H:%M}"
      states:
        full: {format: "{time:%A %d %B, %H:%M}"}
      on:
        left: {cycle: [full]}
```

![The clock turns blue under the pointer, shows the full date after a click, and the time again after another](/shots/state-click.webp)

More: [User states](/docs/styling#user-states)

### Brightness of external monitors

Scrolling on [`backlight`](/docs/modules/backlight) changes the brightness of the monitor that
the bar is on. External monitors are controlled over DDC/CI, which needs access to the I2C bus.

More: [Permissions](/docs/modules/backlight#permissions)

### Scripts and plugins

[`exec`](/docs/modules/exec) shows the output of a command. With `json: true`, it also runs
scripts that were written for the `custom` module of waybar:

```yaml
right:
  - exec:
      command: "~/.config/waybar/scripts/updates.sh"
      json: true
      tick: 30m
```

A [plugin](/docs/plugins) is a module written in any programming language. It can have options,
states and actions like a built-in module, and draw a menu.

More: [JSON](/docs/modules/exec#json), [Writing a plugin](/docs/writing-a-plugin)

## Appearance

### Shader effects

Effects are shaders that kitty runs on the bar and its menus, for example a ripple on a click, or
a highlight that slides to the active workspace. They need `slangc`, and can be paused while the
computer runs on battery:

```yaml
bar:
  shaders: {pause_animations: battery}
left:
  - ws:
      effects:
        indicator: {fill: "#7aa2f7", hover_fill: "#3b4261"}
      item:
        padding: [0, 2]
        states:
          active: {bg: ~, fg: "#1a1b26"}
```

![The pointer moves over the workspaces with a gray highlight following it, a click moves the blue highlight there](/shots/effect-indicator.webp)

![Three clicks at different places of a module, a blue disc grows from each of them](/shots/effect-ripple.webp)

More: [Effects](/docs/effects)

### Separators with the colors of both sides

`@prev` and `@next` are the background colors of the modules before and after a separator:

```yaml
bar:
  layout:
    separator: {format: "\ue0b2", fg: "@next", bg: "@prev"}
```

![Three modules in different colors, with an arrow between them that joins the two colors](/shots/style-neighbor.png)

More: [Neighbor colors](/docs/styling#neighbor-colors)

### Several rows, text sizes and fonts

A bar can be several rows high, and each module can have its own font and text size:

```yaml
bar:
  layout: {rows: 2}
middle:
  - clock: {format: "{time:%H:%M}", text_size: 2x}
```

![A bar two rows high, with a clock in double size](/shots/bar-rows.png)

More: [Rows](/docs/bar#rows), [Text size](/docs/styling#text-size), [Font](/docs/styling#font)

### Hindi, Arabic, Thai and similar scripts

In a terminal, each character has a fixed number of cells, which is too narrow or too wide for
many scripts. pawbar draws the text in these scripts itself, in its real width. The first row is
drawn by pawbar, and the second row by the terminal:

![The word Wikipedia in Hindi, Arabic, Thai, Tamil and Bengali. In the second row, the characters overlap or have gaps between them](/shots/complex-scripts.png)

This works on the bar without any setup, but not in menus.

More: [Complex scripts](/docs/how-it-works#complex-scripts)

## Configuration

### Changes apply on save

pawbar updates the bar when the config is saved. An entry with an error is shown with a warning
sign, and the other modules still work:

![A config is edited below the bar. The clock changes after saving, a misspelled module appears in red, and works after it is corrected](/shots/hot-reload.webp)

More: [Hot reload](/docs/configuration#hot-reload)

### Errors with a position and a suggestion

`pawbar config check` lists all errors in the config, without starting the bar:

```
pawbar.yaml:10:5: right[1].rma: unknown module "rma" (did you mean "ram"?)
```

More: [Errors](/docs/configuration#errors)
