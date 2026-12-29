# Bar and monitors

The `bar` section sets the position, the size and the look of the bar, and
which monitors have one. The last part of this page is
about the top-level `outputs` section, which changes the configuration for a
single monitor.

```yaml
bar:
  layout:
    edge: bottom
    height: 32px
    gap: 1
  bg: "#1a1b26"
  opacity: 0.9
```

Everything on this page applies as soon as the file is saved, except for `font`,
`kitty`, `shaders` and `exit_without_monitors`, which need pawbar to be restarted.

## Position and size

These keys go under `bar.layout`.

| Key | Default | What it does |
|---|---|---|
| `edge` | `top` | the edge of the monitor the bar is on: `top`, `bottom`, `left` or `right` |
| `height` | same as `rows` | thickness of the bar, in cells (`2`) or pixels (`36px`); at least 1 |
| `rows` | `1` | how many rows of text the bar has, from 1 to 8 |
| `margin` | `0` | space between the bar and the edges of the monitor, as a [box](#lengths-and-boxes) |
| `exclusive_zone` | `auto` | the [space kept free of windows](#reserved-space) for the bar: `auto`, `none`, a number of pixels, or `-1` |
| `gap` | `0` | space between neighboring modules, as a [length](#lengths-and-boxes); can be negative |
| `separator` | none | text drawn between neighboring modules, or a mapping with its [style](/docs/arranging#separator-style) |
| `gap_hit` | `1` | how much of the gap reacts to the mouse as part of the modules next to it, from `0` to `1` |

`gap`, `separator` and `gap_hit` can also be set for a group of modules or for a
single place on the bar. [Separators and gaps](/docs/arranging#separators-and-gaps)
covers that.

### Height

The bar is one row of text high by default, so its thickness follows the size of
the font. A `height` in pixels makes it thicker, and the text stays in the middle:

```yaml
bar:
  layout:
    height: 36px
```

![A bar with some space above and below the text](/shots/bar-height.png)

A `height` in cells doesn't center anything. With `height: 3`, the text is in the
first row and the other two are empty.

### Rows

`rows` gives the modules more than one row to use. Their backgrounds fill all of
the rows, and there's room for larger text:

```yaml
bar:
  layout:
    rows: 2
middle:
  - clock:
      format: "{time:%H:%M}"
      text_size: 2x
```

![A bar two rows high, with a clock in double size](/shots/bar-rows.png)

`height` follows `rows` when it isn't set. If both are set, `height` has to be
large enough for all the rows, because anything that doesn't fit is cut off.
[Text size](/docs/styling#text-size) lists the other sizes, and
[`valign`](/docs/styling#vertical-position) moves a module to the top or the bottom row.

### Margin

`margin` moves the bar away from the edges of the monitor, which makes it float:

```yaml
bar:
  bg: "#1a1b26"
  layout:
    height: 32px
    margin:
      x: 12px
      top: 8px
```

![A bar with space on its left, right and top](/shots/bar-margin.png)

### Reserved space

The compositor keeps some space free for the bar, so that windows don't cover it.
`exclusive_zone` sets how much:

| Value | What it does |
|---|---|
| `auto` | reserves the size of the bar |
| a number, such as `60` | reserves that many pixels, which can be more than the bar needs |
| `none` or `0` | reserves nothing, so windows use the space too and cover the bar |
| `-1` | also reserves nothing, and puts the bar at the edge of the monitor even if another panel has reserved space there |

### Left and right edges

A bar on the left or right edge isn't rotated. The modules are still laid out in
a horizontal line, at the top of the bar, and the rest of it stays empty.
`height` is the width of the bar in this case, and its default of one column only
fits a single character, so it has to be set as well. It works, but top and bottom
are what pawbar is made for.

## Lengths and boxes

A length is either a number of cells or a number of pixels:

- `2` or `"2c"` is two cells. A cell is the space one character takes. Since
  characters are taller than they are wide, two cells of vertical space are about
  twice as large as two cells of horizontal space.
- `6px` is six logical pixels, which are scaled along with everything else on a
  HiDPI monitor.

`margin`, and the `padding` of [modules](/docs/styling#style-keys), have a length for
each side. They're written the way CSS does it, and cells and pixels can be mixed:

| Value | Sides |
|---|---|
| `2` | all four |
| `[0, 2]` | top and bottom, left and right |
| `[1, 6px, 0]` | top, left and right, bottom |
| `[1, 2, 3, 4]` | top, right, bottom, left |
| `{x: 2, top: 4px}` | the ones that are named |

A mapping can have any of these keys:

| Key | Sides |
|---|---|
| `top`, `right`, `bottom`, `left` | that side |
| `x` | left and right |
| `y` | top and bottom |

Sides that a mapping leaves out are `0`. A named side is used over `x` and `y`, so
`{x: 2, left: 0}` only adds space on the right. The lengths of a box can't be negative.

Pixel lengths inside the bar are exact with the default `bar.text.rasterize`. If
it's set to `complex` or `false`, modules can only start at whole cells, and
horizontal pixel lengths are rounded up to the next cell.

## Overflow

These keys go under `bar.overflow`. They set what happens when the modules
don't fit next to each other.

| Key | Default | What it does |
|---|---|---|
| `priority` | `[right, left, middle]` | which part of the bar keeps its content, most important first; all three have to be listed |
| `ellipsis` | `"…"` | the text that marks where something was cut off, also written as `{text: "…"}`; `false` draws none |
| `shrink_min` | `3` | the shortest an [elastic placeholder](/docs/format-strings#elastic-text) can get, in columns; at least 1 |

Before anything is cut off, modules with elastic text or
[compact formats](/docs/format-strings#compact-formats) get shorter. If that isn't
enough, the parts of the bar are cut in the order of `priority`, starting from the
end of the list.

The middle always stays in the center of the bar and doesn't move aside for the
the other two. With the default order, a long window title on the left can cover it
completely. To always keep the middle visible, put it first:

```yaml
bar:
  overflow:
    priority: [middle, right, left]
```

## Appearance

These keys go directly under `bar`.

| Key | Default | What it does |
|---|---|---|
| `bg` | from kitty | background of the bar: a [color](/docs/styling#colors), a color with opacity such as `"#1a1b26cc"`, or `transparent` |
| `opacity` | from kitty | opacity of that background, from `0` to `1` |
| `font` | from kitty | the [font](#font) of the bar, the menus and the tooltips |
| `effects` | none | [shader effects](/docs/effects) over the whole bar |

"From kitty" is whatever `kitty.conf` sets. `bar.kitty` can make pawbar use a
different file or none at all, see [How it works](/docs/how-it-works#processes-and-memory).

`bg` and `opacity` only change the bar's own background. Modules with a `bg` of
their own aren't affected by them, and the colors of menus are in
[Menu theme](/docs/mouse#menu-theme). A transparent bar can be split into
[floating segments](/docs/arranging#floating-segments).

`bar.text` sets how the text itself is drawn. It rarely needs to be changed, and
is explained in [Complex scripts](/docs/how-it-works#complex-scripts).

### Font

`font` takes the name of a monospaced font:

```yaml
bar:
  font: JetBrains Mono
```

For a font that isn't monospaced, it takes a mapping with `proportional: true`:

```yaml
bar:
  font: {family: Adwaita Sans, proportional: true, size: 11, weight: 500}
```

| Key | Default | What it does |
|---|---|---|
| `family` | from kitty | name of the font; with `proportional: true`, the system's sans-serif font is the default |
| `proportional` | `false` | `true` allows fonts that aren't monospaced |
| `size` | `12` | size in points; only used with `proportional: true` |
| `weight` | regular | from `1` (thin) to `1000` (black); only used with `proportional: true` |

A proportional font only applies to the modules. Menus and tooltips keep the font from
kitty.

The size of a monospaced font is always 12, whatever `kitty.conf` says. A `font_size` in
`bar.kitty.overrides` changes it for the bar and the menus:

```yaml
bar:
  kitty:
    overrides: ["font_size=14"]
```

A module can have a [font of its own](/docs/styling#font).

## Fullscreen reveal

A fullscreen window covers the bar. With `fullscreen_reveal` on, moving the
pointer to the edge of the monitor and keeping it there brings the bar up over the
window. It goes away again once the pointer leaves it, or once the menu that was
opened from it is closed.

```yaml
bar:
  shaders: true
  fullscreen_reveal: true
```

![The pointer reaches the top of a fullscreen window, the bar drops down over it, and goes away again once the pointer leaves](/shots/fullscreen-reveal.webp)

It's off by default. A mapping turns it on and changes how it behaves:

| Key | Default | What it does |
|---|---|---|
| `delay` | `200ms` | how long the pointer has to stay at the edge |
| `hide_delay` | `250ms` | how long the bar stays after the pointer has left |
| `duration` | `220ms` | length of the animation; `0s` for none |
| `effect` | `drop` | the animation: `drop`, `slide`, `none`, or the name of [another effect](/docs/effects) |

```yaml
bar:
  shaders: true
  fullscreen_reveal:
    delay: 100ms
    effect: slide
```

`drop` and `slide` have parameters, which go in a mapping under the name of the effect,
for example `effect: {drop: {spread: 0.2}}`:

| Parameter | Effect | Default | What it does |
|---|---|---|---|
| `tint` | both | `"@accent"`, or the text color without such a variable | color of the line along the moving edge |
| `spread` | `drop` | `0.45` | how far the ends of the bar lag behind the pointer's position, from `0` to `0.8` |

The animation is a shader effect, so it needs [`bar.shaders`](/docs/effects#enabling).
Without it the bar appears and disappears at once.

On Hyprland and sway, pawbar can detect which monitors have a fullscreen window, and
the edge is only active there. Other Wayland compositors don't provide this information,
so the edge is active all the time. The reveal works for bars at the top and the bottom, and isn't
available on X11.

## Hover and press timing

These keys go under `bar.motion`. They set how fast [effects](/docs/effects) react
to the pointer, and do nothing without `bar.shaders`. The three times are for half of
the change, because it slows down towards the end.

| Key | Default | What it does |
|---|---|---|
| `hover_in` | `45ms` | fading in when the pointer enters a module |
| `hover_out` | `90ms` | fading out when it leaves |
| `press` | `30ms` | reacting to a mouse button |
| `spring.stiffness` | `260` | how quickly a highlight moves from one place to the next; higher is faster |
| `spring.damping` | no overshoot | how quickly that movement settles; lower values make it bounce. The default depends on `stiffness`, and is about `32` for `260` |

In this recording, the module turns blue under the pointer and orange while a mouse
button is held down. Each row changes one of the keys, to a much higher value than
the default so that the difference is easy to see:

![Four bars with the same pointer movement and click, one with the defaults and one each with a slower hover_in, hover_out and press](/shots/motion-hover.webp)

The two `spring` keys are for effects that move a highlight around inside a module.
The only built-in one is `indicator`, which isn't on by default. Here it follows the
active workspace:

![Three bars switching between workspaces 3 and 6: with the defaults the highlight slides over, with a stiffness of 40 it takes longer, with a damping of 8 it bounces around the target](/shots/motion-spring.webp)

```yaml
bar:
  shaders: true
  motion:
    hover_out: 200ms
    spring:
      damping: 20
```

## Monitors

pawbar puts a bar on every monitor. A monitor that's plugged in later gets a bar
too, and unplugging one removes its bar. `outputs` under `bar` limits this to
certain monitors:

```yaml
bar:
  outputs: [eDP-1, HDMI-A-1]
```

It takes a single name, a list of names, `all` or `none`. A monitor in the list
doesn't have to be connected. It gets its bar when it is. With `none`, pawbar exits
right away if it's just being started, and removes its bars but keeps running if
it's already up.

kitty can list the names of the connected monitors:

```sh
kitten panel --output-name=list
```

It prints the name of each monitor, with its description below.

`pawbar run --output HDMI-A-1` uses the given monitor for that run and ignores
`bar.outputs`. The flag can be repeated.

When the last monitor is disconnected, pawbar keeps running without a bar and waits
for one to come back. With `exit_without_monitors: true` under `bar`, or the
`--exit-without-monitors` flag, it exits instead.

[`ws`](/docs/modules/ws) and [`window`](/docs/modules/window) show the workspaces
and the focused window of the monitor their bar is on. Both have a `monitor` option
to change that.

## Per-output overrides

The top-level `outputs` section changes the configuration for one monitor. Each
entry is named after a monitor and can contain `bar`, `theme`, `left`, `middle` and
`right`:

```yaml
bar:
  layout:
    gap: 1
left: [ws, window]
middle: [clock]
right: [volume, battery]

outputs:
  HDMI-A-1:
    bar:
      layout:
        height: 40px
    middle:
    right: [volume, clock]
```

Here the bar on `HDMI-A-1` is 40 pixels high, has nothing in the middle, and has the
volume and the clock on the right. Its gap and its left side are the same as on the
other monitors.

- `bar` and `theme` are merged with the main configuration, so an entry only needs
  the keys that are different.
- `left`, `middle` and `right` replace the whole list. Leaving the value empty, like
  `middle:` above, removes everything from that part.

Some settings belong to pawbar as a whole and are only read from the main `bar`
section. These are `outputs`, `exit_without_monitors`, `font`, `kitty`, `shaders`, the size
of the menu pool, and whether `fullscreen_reveal` is on, along with its delays.
The edge for the reveal also comes from there, so it doesn't work on a monitor whose
bar is on the opposite edge.

`pawbar config resolved --output HDMI-A-1` prints the modules of that monitor with
everything merged. `pawbar config check` reports an entry for a monitor that
`bar.outputs` leaves out, since it would never be used.

## Other keys

These keys also go directly under `bar`:

| Key | Default | What it does |
|---|---|---|
| `strict` | `false` | treats every problem in the configuration as an error, see [Errors](/docs/configuration#errors) |
| `defaults` | `true` | `false` turns off the [defaults](/docs/configuration#defaults) of all modules |
| `exit_without_monitors` | `false` | exits when there's no [monitor](#monitors) left |

And these are mappings that are explained on other pages:

| Key | Contains | Page |
|---|---|---|
| `scroll` | `smooth`, `step`, `momentum`, `acceleration` | [Scrolling](/docs/mouse#scroll) |
| `menus` | `switch_on_hover`, `align`, `margin` | [Menus](/docs/mouse#menus-on-hover) |
| `menus` | `target`, `max` | [Processes and memory](/docs/how-it-works#processes-and-memory) |
| `shaders` | `compile_all`, `async`, `prewarm_kitty`, `prewarm_unused`, `effects_dir`, `pause_animations` | [Effects](/docs/effects#enabling) |
| `kitty` | `config`, `overrides`, `command` | [Processes and memory](/docs/how-it-works#processes-and-memory) |
| `text` | `rasterize`, `baseline_nudge` | [Complex scripts](/docs/how-it-works#complex-scripts) |
