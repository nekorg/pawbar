---
next:
  text: 'Modules'
  link: '/docs/modules'
---
# Configuration

One yaml file, hot-reloaded, with every problem reported at its line and
column. No templating language, no plugin manager, no "just source this
lua file". You write what you want different from the defaults and leave
the rest alone.

pawbar reads `$XDG_CONFIG_HOME/pawbar/pawbar.yaml`, which is usually
`~/.config/pawbar/pawbar.yaml`, or whatever `--config` or `PAWBAR_CONFIG`
names. Six top-level sections, all optional:

```yaml
bar:      # bar-global settings
theme:    # variables, bar-wide default styling, menu styling
left:     # modules anchored left
middle:   # modules centered
right:    # modules anchored right
outputs:  # per-monitor overrides of everything above
```

Every issue comes with its position and a "did you mean" where one fits.
A broken module entry draws as an error chip (`⚠name`) and the rest of
the bar runs; set `bar.strict: true` or pass `--strict` to refuse to start
instead. `pawbar config check` validates and exits, `pawbar config
resolved` prints the fully merged configuration of every slot. See
[CLI](/docs/cli).

# `bar`

Every key, at its default:

```yaml
bar:
  layout:
    edge: top
    height: 1
    rows: 1
    margin: 0
    exclusive_zone: auto
    gap: 0
    separator: ""
    gap_hit: 1
  overflow:
    priority: [right, left, middle]
    ellipsis: "…"
    shrink_min: 3
  bg: ""
  opacity: ~
  font: ""
  effects: ~
  text:
    rasterize: layout
    baseline_nudge: 0
  motion:
    hover_in: 45ms
    hover_out: 90ms
    press: 30ms
    spring: { stiffness: 260 }
  scroll:
    smooth: true
    step: 60
    momentum: false
    acceleration: 0
  strict: false
  defaults: true
  outputs: all
  exit_without_monitors: false
  shaders: false
  fullscreen_reveal: false
  kitty:
    config: inherit
    overrides: []
    command: kitty
  menus:
    target: 2
    switch_on_hover: false
    align: { click: pointer start, hover: module center }
    margin: { menu: 12px, tooltip: 12px }
```

## `layout`

Where the bar sits and how big it is.

| key | default | meaning |
|---|---|---|
| `edge` | `top` | `top`, `bottom`, `left` or `right` |
| `height` | `rows` | thickness in cells (`2`) or logical pixels (`"36px"`) |
| `rows` | `1` | logical cell rows, 1 to 8 |
| `margin` | `0` | distance from the monitor edges, in [cells or pixels](#lengths-and-boxes) |
| `exclusive_zone` | `auto` | space the compositor reserves for the bar: `auto`, `none`, or an int |
| `gap` | `0` | empty space between adjacent modules on a side |
| `separator` | `""` | divider between them, plain text or a styled [separator](#separators-and-gaps) |
| `gap_hit` | `1` | fraction of the join claimed by its two neighbors for pointer events |

### Lengths and boxes

**A bare integer counts cells.** `2` and `"2c"` mean the same thing.
Write `"6px"` for six logical pixels. Horizontal cells are columns,
vertical cells are rows. They are seldom square.

`padding` buys room inside the background. `bar.layout.margin` leaves
room between the panel and the monitor edges. Both take the same
nonnegative lengths in CSS order. Mix units as you deem fit.

| spelling | sides |
|---|---|
| `2` or `[2]` | all four |
| `[0, 2]` | vertical, horizontal |
| `[1, "6px", 0]` | top, horizontal, bottom |
| `[1, 2, 3, 4]` | top, right, bottom, left |
| `{x: 2, y: 0, left: "4px"}` | `x` sets left and right, `y` sets top and bottom. Named sides win. |

With `bar.text.rasterize: layout` (the default) or `full`, pixel
padding, a pixel gap or a negative gap puts the bar on **pixel
coordinates** once the fonts load. Shaped text gets its measured
advance. Backgrounds, effects, clicks and tooltip anchors
use the same edges. A 56px label with 3px on either side occupies
62px. Follow it with a 3px gap and the next label starts at 65px.
The terminal is hereby excused from rounding every damn edge.

With `false` or `complex`, the **cell grid** rounds positive pixel
lengths up. Images use the pixels left by vertical padding. Text on the
grid uses whole rows, with `valign` positioning it in what remains.
In pixel layout, `valign` places the line in the remaining height.
**Padding moves the line and leaves the font size alone.** Tall glyphs
can enter the padding. The outer box clips them. Leave no height at
all and the text disappears. Menu and tooltip panels take pixel
padding directly.

::: warning Upgrading
Two changes are silent. **`[a, b]` now means vertical, horizontal**
everywhere. For the old left/right pair write `{left: a, right: b}`.
For the old menu or tooltip pair write `[b, a]`. **Bare margins now
count cells.** To keep an eight-pixel margin, write `margin: "8px"`.
:::

## `overflow`

What gives when the sides do not fit.

| key | default | meaning |
|---|---|---|
| `priority` | `[right, left, middle]` | which anchors keep their content; earlier wins, all three required |
| `ellipsis` | `"…"` | marks truncation points; `false` turns it off |
| `shrink_min` | `3` | floor, in columns, an [elastic placeholder](#elastic-text) never shrinks below |

A middle block never leaves its centred columns, so a long left side can
cover it and it simply will not draw. Put `middle` first if something
there must always be visible. The full order of events is in
[Elastic text](#elastic-text).

## Look

| key | default | meaning |
|---|---|---|
| `bg` | kitty's | bar background: `#rrggbb[aa]`, `@var`, a color name, or `transparent` |
| `opacity` | kitty's | background opacity of the bar window, `0` to `1` |
| `font` | kitty's | font family every panel draws with; see [Complex scripts](#complex-scripts) |
| `effects` | none | shader effects over the whole bar; see [Shader effects](/docs/effects) |
| `text.rasterize` | `layout` | how much [bar text](#complex-scripts) pawbar draws itself |
| `text.baseline_nudge` | `0` | shift drawn complex-script runs by this many pixels, -64 to 64 |

## `motion`

Timing for shader easing and the rect springs effects like `spring` ride.

| key | default | meaning |
|---|---|---|
| `hover_in` | `45ms` | ease into hover (`c.hover` in shaders) |
| `hover_out` | `90ms` | ease out of hover |
| `press` | `30ms` | ease into press (`c.press`) |
| `spring.stiffness` | `260` | spring stiffness for `active_rect` and `hover_rect` |
| `spring.damping` | critical | spring damping; unset is `2 * sqrt(stiffness)`, no overshoot |

## `scroll`

How touchpads and high resolution wheels scroll. Needs kitty 1.0 or newer,
which reports how far they moved. Older kitty turns all scrolling into wheel
clicks itself and none of this applies.

| key | default | meaning |
|---|---|---|
| `smooth` | `true` | verbs that can take part of a step get it as the fingers move, so volume and brightness glide; `false` makes every binding move a whole step at a time |
| `step` | `60` | logical pixels of touchpad travel that make one step; a wheel click is always one |
| `momentum` | `false` | keep the scrolling kitty makes up after the fingers lift |
| `acceleration` | `0` | touchpad only: scroll further the faster the fingers move, `0` is off |

Acceleration multiplies the distance by `1 + acceleration * (speed / 1000)^1.5`,
speed in logical pixels per second. Slow, careful scrolling stays as it is;
a quick flick at 2000px/s with `acceleration: 1` goes about 3.8 times as far.

Only `volume-up`, `volume-down`, `brightness-up` and `brightness-down`
take part of a step. Every other binding, `run:` and the like included,
fires once for each whole step.

## Behaviour

| key | default | meaning |
|---|---|---|
| `strict` | `false` | any config issue aborts startup and rejects hot reloads |
| `defaults` | `true` | `false` drops every module's [shipped defaults](#shipped-defaults) bar-wide |
| `outputs` | `all` | which monitors get a bar; see [Monitors](#monitors) |
| `exit_without_monitors` | `false` | exit instead of waiting when the compositor reports no monitors |
| `kitty` | | the kitty instance; see [Processes and memory](#processes-and-memory) |
| `menus` | | `switch_on_hover`, see [Menus on hover](#menus-on-hover); `align`, see [Where menus open](#where-menus-open); the rest is the warm menu pool, see [Processes and memory](#processes-and-memory) |

## `shaders`

Turns on kitty custom shader effects: `true`, or a mapping with
`enabled: true` and its settings. They need `slangc` and kitty 0.49 or
newer; without either, pawbar says so in its log, in a notification and in
`pawbar config check`, and runs without effects. The settings, caching and
restart rules are in [Shader effects](/docs/effects#enabling).

With shaders off, `custom_shaders` from your `kitty.conf` run on the bar
and menus too. kitty has no value that clears that option, so use
`kitty.config: none` if they get in the way.

## `fullscreen_reveal`

Shows the bar above fullscreen windows while the pointer dwells on the top
edge of the screen. Off by default; `true` takes the defaults below, a
mapping tunes them. Changes apply on reload.

```yaml
bar:
  fullscreen_reveal:
    enabled: true      # implied by writing a mapping
    delay: 200ms       # dwell on the edge before revealing
    hide_delay: 250ms  # grace period after the pointer leaves the bar
    duration: 220ms    # animation length, reveal and hide
    effect: beam       # beam, drop, holo, slide, none, or { name: { param: value } }
```

On Hyprland and sway/i3 the trigger is armed only on monitors showing a
true fullscreen window; a maximized window with the bar still visible does
not count. Other compositors fall back to pointer-crossing detection and
park the trigger while the pointer is on the bar. A menu opened from a
revealed bar keeps it up until the menu closes.

With shaders on, the transitions run `effect` over the whole bar. `beam`,
`drop`, `holo` and `slide` are short for the `reveal.*` built-ins, and any
user shader works too. `effect: none` or `duration: 0s` makes it instant.
See [Built-in effects](/docs/effects#built-in-effects).

# `theme`

```yaml
theme:
  vars:
    accent: "#7aa2f7"
    warn: orange
  defaults:
    fg: "@accent"
    states:
      hover: { bold: true }    # every module's hover
  modules:
    ws:                        # every ws, on every bar
      item:
        states:
          active: { bg: "@accent" }
  menus:
    bg: "#1a1b26"
    states:
      hover: { bg: "@accent", fg: "@black" }
```

- `vars`: named values, referenced anywhere as `@name`. The built-in names
  `@default`, `@urgent`, `@error`, `@warning`, `@active`, `@cool`,
  `@special`, `@black`, `@good` and `@color0` to `@color255` work wherever
  your vars do not shadow them. `prev` and `next` are taken: they are the
  [neighbor colors](#neighbor-colors).
- `defaults`: a [block](#blocks) applied to every module, plus per-state
  blocks under `states:`.
- `modules`: the same, per module name, plus [`item:`](#item-gaps) on
  `ws` and `tray`. Module options (`tick`, `monitor`, ...) belong to entries, and `group` is not a
  module, so `modules.group` is an error. A [`when:` state](#data-states)
  goes here rather than in `defaults`, since only a named module has data
  to test.
- `menus`: the look of every menu and tooltip panel.

## `theme.menus`

| key | meaning |
|---|---|
| `bg`, `fg` | item colors; `bg` also fills the panel |
| `bold`, `italic`, `underline`, `dim` | item attributes |
| `opacity` | panel background opacity, `0` to `1`; unset takes `background_opacity` from your `kitty.conf` |
| `padding` | [padding](#lengths-and-boxes) inside the panel, e.g. `["4px", "8px"]` |
| `max_width` | widest a list menu gets: [cells or pixels](#lengths-and-boxes), or a share of the monitor (default `"50%"`) |
| `effects` | shader effects over menu panels |
| `states.hover`, `states.pressed`, `states.disabled` | item style in that state, over the base |
| `separator.fg` | separator row color |

# Monitors

One pawbar runs the whole desktop. It puts a bar on every monitor, pinned
to it, and follows the compositor: plug a monitor in and its bar appears,
unplug it and the bar goes with it. Run it once. A second instance refuses
to start, because the alternative is two bars on every screen and a very
confused you.

```yaml
bar:
  outputs: all              # every monitor (the default)
  # outputs: eDP-1          # just the laptop screen
  # outputs: [eDP-1, HDMI-A-1]
  # outputs: none           # no bars at all
```

Names are the compositor's (`hyprctl monitors`, `swaymsg -t get_outputs`,
`wlr-randr`). Naming a monitor that is not plugged in is fine; its bar
shows up when it does. `pawbar run --output NAME` overrides the selection
for one run and can be repeated.

With no monitors at all (everything unplugged, lid closed) pawbar waits:
no bars, no kitty, just the supervisor, and it rebuilds everything when a
monitor comes back. Set `bar.exit_without_monitors: true` or pass
`--exit-without-monitors` to exit instead, for setups where something else
starts pawbar per seat. `outputs: none` is different: it is a config that
asks for no bars, so pawbar keeps running and picks up the next reload.

## Per-output overrides

The top-level `outputs:` section tailors one monitor's bar. Each entry
takes the same keys as the root document and applies over it:

```yaml
bar:
  layout: { gap: 1 }
left:  [ws, window]
right: [volume, clock]

outputs:
  HDMI-A-1:
    bar: { layout: { gap: 2 } }   # merged key by key
    right: [clock]                   # replaces the side
    middle:                          # empty: clears the side
```

| section | how it applies |
|---|---|
| `left`, `middle`, `right` | replaced whole when mentioned; mentioned with nothing under it clears the side |
| `bar` | merged key by key |
| `theme` | merged key by key; `vars` merge, `defaults` merge per key, a state block replaces that state |

`pawbar config check` validates every section, and `pawbar config
resolved --output HDMI-A-1` prints that monitor's merged configuration. An
`outputs:` entry for a monitor `bar.outputs` does not select is reported,
since it can never apply.

Modules that mean something different per screen follow their bar's
monitor: [`ws`](/docs/modules#ws) shows that monitor's workspaces and
[`window`](/docs/modules#window) its focused window. Menus open on the
monitor they were clicked from, at its scale.

# Modules

Each side is a list. An entry is a bare name, a `name: {options}`
mapping, or `name: "text"`, which is shorthand for `name: {format: "text"}`:

```yaml
left:
  - ws
  - join: {gap: 1, separator: "│"}
middle:
  - clock:
      format: "{time:%H:%M}"
right:
  - volume
```

What each module offers is in the [module reference](/docs/modules).

## Separators and gaps

**`gap` is empty space.** The parent supplies its background. With a
`separator` you get `A gap separator gap B`, with the full gap on
*each* side. Without one you get `A gap B`. A negative gap moves the
next box back over the preceding one. In pixel layout the boxes
stack. Transparent parts show the earlier drawing, opaque parts
cover it. **The later box gets the click** either way. On the cell grid
the later box overwrites the preceding cells.

A separator takes text, or a mapping of `format`, colors, attributes and
`padding`. It has no data for placeholders. A powerline divider needs
only the [neighbor colors](#neighbor-colors).

```yaml
bar:
  layout:
    separator: {format: "\ue0b0", fg: "@prev", bg: "@next"}
```

For one exception, put a **`join`** between the entries. It inherits
each key you leave out. A length sets `gap`, other text sets `separator`.

```yaml
bar:
  layout: {gap: 1}
right:
  - cpu
  - join: 0
  - ram
  - join: "6px"
  - disk
  - join: "│"
  - clock
```

`- join: {gap: 0, separator: ""}` cancels both, whatever the parent
says. Use `separator: "2"` to draw a literal 2. The old `sep`, `space`
and `gap` entries are gone. Move text or a mapping from a container's
old `gap` to `separator`, or count the blanks and give `gap` the number.

`gap_hit` ranges from `0` to `1`. At `1` the neighbors split the
entire join, divider and all. At `0.5` each gets the nearest quarter.
At `0` neither gets a damn thing. The split uses device pixels in
pixel layout and half cells on the grid.

An empty module takes no room. A join facing only empty modules goes
with them. A join written at the very edge of a side stays there.

### Item gaps

`ws` and `tray` have two boxes apiece. The module encloses the whole
row. **`item` styles one workspace or icon.** Set `gap`, `separator`
and `gap_hit` on the module to space its items. These use the module's
own defaults, independently of the bar and enclosing groups. Empty
items get no gap. `@prev` and `@next` have no business in an item
separator, whose neighbors are both the same module.

```yaml
left:
  - ws:
      padding: [0, 2]
      gap: 1
      format: "{name}"
      item:
        padding: [0, 1]
        effects: {spring: false}
        states:
          active: {bold: true}
          hover: {underline: true}
  - tray:
      item: {padding: "5px"}
```

Module padding wraps the lot once. Its background and effects span
the row, gaps included. Each item inherits the module's colors,
format, cursor, tooltip and font. It gets its own padding and effects.
Use `item.bg` to paint over the module background.

`item` takes [block keys](#blocks) and `states`. Options and bindings
stay on the module. Put workspace states such as `active` under
`item.states` and attached effects such as `spring` under `item.effects`.
Theme them in `theme.modules.ws.item` or `theme.modules.tray.item`.
`theme.defaults` applies to the module alone.

## Groups and drawers

A `group` wraps a run of entries so they share styling, padding, a
tooltip, bindings and effects. Groups nest.

```yaml
right:
  - group:
      bg: "#24283b"
      padding: [0, 1]
      gap: 1
      modules:
        - cpu
        - ram
        - disk
```

| key | meaning |
|---|---|
| `modules` | the entries inside, required |
| `id` | a unique name; also a target for `pawbar dev preview --hover` and friends |
| `gap`, `separator`, `gap_hit` | [spacing](#separators-and-gaps) between children, inherited key by key from the enclosing group or side |
| `padding` | room inside the group's edges; see [Blocks](#blocks) |
| style keys | `fg`, `bg`, the attributes, `cursor`, `text_size`, `valign`, `font`: inherited by the children |
| `effects`, `tooltip`, `on`, `priority` | apply to the group as a whole |
| `drawer` | collapse the group behind one child |

A drawer shows only its leader and reveals the rest on hover or click:

```yaml
- group:
    drawer: click        # or hover, or a mapping
    modules: [volume, backlight, bluetooth]
```

| `drawer` key | default | meaning |
|---|---|---|
| `reveal` | `hover` | `hover` or `click` |
| `leader` | `first` | which child stays visible: `first` or `last` |
| `hide_delay` | `400ms` | how long the drawer stays open after the pointer leaves |

## Shipped defaults

A module's defaults are not baked into code. Each module ships a small
yaml file, in exactly this syntax, that forms the bottom layer of its
cascade. A bare `- ws` gets that file and nothing more, so everything the
bar does is written down somewhere you can read:

```sh
pawbar config defaults        # list modules
pawbar config defaults ws     # print ws's shipped defaults
```

You control the whole layer:

```yaml
- ws:
    on:
      left: ~            # unbind a shipped binding
    item:
      states:
        active: ~        # drop a shipped state's styling

- clock: { defaults: false }   # start this entry from nothing
```

With `defaults: false`, per entry or bar-wide, the entry is fully manual:
a module with placeholders needs an explicit `format`, and every option it
declares (`tick`, `warn_at`, ...) must be set. Anything missing is a
config error naming the absent keys.

## Blocks

A *block* is the styling surface every module, group and state shares.
Every key is optional; unset keys inherit from the layer below.

| key | meaning |
|---|---|
| `fg`, `bg` | colors: CSS names, `#hex`, `rgb(r,g,b)`, `@var` |
| `bold`, `dim`, `italic`, `underline`, `blink`, `reverse`, `strikethrough` | booleans |
| `format` | [format string](#format-strings), or a list from widest to most [compact](#compact-formats) |
| `padding` | [space inside the box](#lengths-and-boxes) on all four sides, e.g. `[0, "6px"]` |
| `cursor` | pointer shape on hover ([CSS cursor names](https://developer.mozilla.org/en-US/docs/Web/CSS/cursor)) |
| `tooltip` | hover tooltip; see [Tooltips](#tooltips) |
| `effects` | shader effects; see [Shader effects](/docs/effects#configuring-effects) |
| `text_size` | kitty text sizing: `"2x"`, `"3/4"`, `"scale:2"`, or `{scale, width, fraction, valign, halign}` |
| `valign` | how a one-row module sits in a multi-row bar: `auto`, `top`, `center`, `bottom`, `scale` |
| `font` | per-module font: a family, or `{family, size, weight, proportional}` |

`priority` sits next to the block keys but is not one: it belongs to the
entry, not to a state, and orders which modules go
[compact](#compact-formats) first.

Block keys go at the top level of an entry:

```yaml
- clock:
    fg: "@accent"
    format: "{time:%H:%M}"
```

### Neighbor colors

`@prev` and `@next` are the background of whatever sits before or after,
which is how separators blend into both sides without hardcoding a color
per join. They work in `fg` and `bg`, in `join` entries and `bar.layout.separator`,
and in inline tags:

```yaml
right:
  - join: {separator: {format: "\ue0b2", fg: "@next", bg: "@prev"}}
  - cpu: { bg: "#3b4261" }
  - join: {separator: {format: "\ue0b2", fg: "@next", bg: "@prev"}}
  - clock: { bg: "@accent", fg: "@black" }
```

The neighbor is the nearest unit with something drawn: gaps are skipped, a
group counts as one unit (its padding, or its edge child), and the search
walks out of a group to find what sits beyond it. Off the end of the bar
the neighbor is `bar.bg`. When even that is unset, a `bg` falls back to
the default and an `fg` to the entry's own background, so the glyph melts
into its own cell rather than vanishing. A chain of `@prev`s resolves; a
loop resolves to the default.

## Format strings

| syntax | meaning |
|---|---|
| `{name}` | a placeholder the module provides |
| `{name:spec}` | formatted: strftime for times (`{time:%A %d}`), printf without the `%` otherwise (`{vol:3}`, `{load:.2f}`) |
| `{name~}`, `{name~2}` | [elastic](#elastic-text), with an optional weight |
| `{name~,middle}`, `{name~2,start}` | elastic, cut somewhere other than the end |
| `{expression}` | any [expression](#expressions) over the placeholders |
| `[style]text[/]` | [inline style](#inline-styles) |
| <code>&#123;&#123;</code> <code>&#125;&#125;</code> `[[` `]]` | literal braces and brackets |

Spec, weight and cut combine: `{title~2,middle:.60s}`. Unknown placeholders are config
errors, so a typo fails at load, not at 3am when the battery finally
discharges.

### Expressions

Anything in braces that is not a plain name is an
[expr](https://expr-lang.org/docs/language-definition) expression:

```yaml
format: "{vol > 0 ? icon : '󰖁'} {vol}%"
format: "{upper(class)}"
format: "{fmt(used / total * 100, '.1f')}%"
```

Specs and `~` only go on plain names. Inside an expression, use the
functions:

| function | equivalent |
|---|---|
| `fmt(v, spec)` | `{v:spec}` |
| `shrink(s)`, `shrink(s, w)`, `shrink(s, w, 'middle')` | `{s~}`, `{s~w}`, `{s~w,middle}` |
| `style(s, spec)` | `[spec]s[/]` |
| `clamp(v, lo, hi)` | bound a number |
| `sub(s, regex, repl)` | replace every match; `$1` in `repl` is the first group |

`sub` speaks [RE2](https://github.com/google/re2/wiki/Syntax). Put the
pattern in backticks, which expr reads raw; in single quotes `\s` is an
"invalid char escape" at load. YAML gets the first go at backslashes, so
in a double-quoted format they are doubled and in a single-quoted one
they are not. `$1` in the replacement is the first group. A broken
literal pattern fails at load.

```yaml
# both strip a browser suffix
format: "{sub(title, `\\s+-\\s+Mozilla Firefox$`, '')}"
format: '{sub(title, `\s+-\s+Mozilla Firefox$`, "")}'
# 1:web is 1
format: "{sub(name, `^(\\d+):.*`, '$1')}"
```

Every expr builtin (`upper`, `trim`, `len`, `round`, `join`, ...) works.
A placeholder named like a builtin (backlight's `max`) means the
placeholder. Unknown functions are config errors.

### Inline styles

A `[style]` tag takes space-separated tokens. `[/]` closes the innermost
tag; tags nest and inherit from the block.

| token | sets |
|---|---|
| `@var`, `#rrggbb`, `#rgb`, a color name, `default` | fg |
| `fg:<color>` | fg |
| `on <color>`, `bg:<color>` | bg |
| `bold`/`b`, `dim`, `italic`/`i`, `underline`/`u`, `blink`, `reverse`, `strike`/`s` | that attribute |
| `no<attr>`, `!<attr>` | clears it |

```yaml
format: "{icon}[bold @urgent]{bat}%[/]"
```

### Lookup tables

`maps` holds named tables a format reads as `maps.<table>[key]`. A missing
key is `nil`, so `??` supplies the fallback:

```yaml
- window:
    format: "{maps.icons[class] ?? '󰖯'} {title~}"
    maps:
      icons:
        kitty: "󰄛"
        firefox: "󰈹"
```

Values are text, numbers or bools. `maps` merges like any block key, table
by table and key by key, so `theme.modules.window.maps` can hold the icons
for every bar and an entry adds two more. `maps: ~` drops everything
inherited, `icons: ~` drops one table, `kitty: ~` one key. A table the
format names but nobody defines is a load error, with a guess at what you
meant.

Keys are text. A number looked up as-is finds nothing, so convert it:
`{maps.names[string(id)] ?? id}`.

## Elastic text

When the bar runs out of room something has to give, and by default it is
whatever sits at the end. Mark what *should* give with `~`:

```yaml
- mpris:
    format: "{title~} • {artists~}"
```

The `•` is now untouchable and the title and artists shrink instead,
fairly: the longer one gives until both are the same length, then they
shorten together. Weights bias the split: `{title~2} • {artists~1}` keeps
twice the columns for the title. Nothing shrinks below
`bar.overflow.shrink_min`.

The cut goes at the end unless you say otherwise: `{title~,middle}` keeps
both ends of a long path or title, `{title~,start}` keeps the tail. The
comma is required, so a weight and a cut read `{title~2,middle}`. Scripts
that cannot be cut safely in the middle (complex shaping, a multi-row
bar) are cut at the end instead.

In an expression, wrap the value: `{shrink(upper(title), 2)}`. Wrap the
outermost value; a function applied after `shrink` (`{upper(shrink(title))}`)
can wipe the marking and leave rigid text. Concatenating after it is fine.

The order of events when the bar overflows:

1. Each anchor is fitted into the room its position leaves it, in
   `bar.overflow.priority` order. A middle module is centred, so it splits
   the bar in half: with a clock in the middle, the right side only gets
   the columns past it, however empty the left half is.
2. Elastic text shrinks.
3. Modules step down their [compact formats](#compact-formats).
4. Blocks are trimmed by `bar.overflow.priority`.

## Compact formats

Shrinking only makes text shorter. When a module would rather *drop* part
of itself, give `format` a list, widest first:

```yaml
- battery:
    format:
      - "{icon}{bat}% ({hours}h{minutes}m)"
      - "{icon}{bat}%"
      - "{icon}"
```

The bar shows the first entry that fits. Nothing steps down while elastic
text still has room to give: text shortens first, structure goes last.

When several modules could step down, the lowest `priority` goes first;
ties break toward the middle of the bar, so the outer edges keep their
detail longest.

```yaml
- cpu: { priority: -1 }     # first to go compact
- clock: { priority: 1 }    # last
```

`priority` defaults to `0` and can come from shipped defaults. Levels are
recomputed on every redraw, so widening the bar gives everything back.
`hover` pairs well with it, re-expanding a module under the pointer:

```yaml
- battery:
    format: ["{icon}{bat}%", "{icon}"]
    states:
      hover: { format: "{icon}{bat}% ({hours}h{minutes}m)" }
```

## Tooltips

`tooltip` opens a floating panel after the pointer rests on a module or
group. A string is its format; `false` removes an inherited one.

```yaml
- battery:
    tooltip: "{hours}h {minutes}m left"

- volume:
    tooltip:
      format: "{sink}"
      delay: 500ms
```

| key | default | meaning |
|---|---|---|
| `format` | | what it shows, with the module's placeholders |
| `delay` | `250ms` | hover time before it opens |
| `max_width` | `48` | wrap width in cells |
| `padding` | `{x: 1, y: 0}` | [padding](#lengths-and-boxes) inside the tooltip, e.g. `"6px"` |
| `fg`, `bg`, `opacity` | `theme.menus` | colors and background opacity |
| `effects` | | shader effects on the tooltip panel |

## States

Modules turn named *condition states* on and off themselves (`muted`,
`charging`, `high`, ...). A state carries a block that applies while it is
active:

```yaml
- volume:
    states:
      muted: { fg: "@warning", format: "{icon} --" }
```

States can override module options too: a clock state with `tick: 1m`
changes the refresh rate while it is active.

*User states* are ones you invent and toggle from bindings, which is how
"click to switch format" works:

```yaml
- clock:
    format: "{time:%H:%M}"
    states:
      full: { format: "{time:%A %d %B %H:%M:%S}" }
    on:
      left: { cycle: [full] }
```

`hover` and `pressed` on the module cover the whole module. Put them in
[`item.states`](#item-gaps) to light up just the workspace or tray
icon under the pointer. The `on: hover` binding and the module's hover
hook still apply to the whole module.

### Data states

A state with `when:` turns itself on from the module's data. The
expression sees the placeholders and `states`, one flag per condition
state:

```yaml
- cpu:
    states:
      busy: { when: "cpu > 80", fg: "@warning" }
- volume:
    states:
      loud: { when: "vol > 100 && !states.muted", bold: true }
```

On `ws` and `tray`, a module-level `when:` sees only `states`, including
user states, `hover` and `pressed`. Test workspace data such as
`windows > 0` under `item.states`.

A placeholder the module doesn't have right now makes the expression
false; a result that isn't `true` or `false` is logged once and the state
stays off. A typo in `states.<name>` fails at load.

Data states style; they don't steer. They can't set module options (those
settle before there is data), bindings can't `set` or `cycle` them, and
they can't read `maps`. They live on entries, shipped defaults and
`theme.modules`, not in `theme.defaults`. Redefine one higher up and its
`when:` replaces the lower one.

### Merge priority

Low to high, later layers override earlier ones per key:

1. the module's [shipped defaults](#shipped-defaults)
2. `theme.defaults`
3. `theme.modules.<name>`
4. the style keys of enclosing [groups](#groups-and-drawers), outermost
   first
5. the entry's top-level block keys
6. active states: condition states in the module's declaration order,
   then [data states](#data-states), then user states, `hover`,
   `pressed`. Each state's block is itself merged from the shipped
   `states.<s>`, `theme.defaults.states.<s>`,
   `theme.modules.<name>.states.<s>` and the entry's `states.<s>`.

## `on:` bindings

```yaml
on:
  left: toggle-mute              # a module verb
  right: { run: "pavucontrol" }
  middle: { notify: "hello" }
  scroll-up: volume-up
  hover: { set: expanded }       # state held while hovering
  # hover: { verb: menu, delay: 400ms }   # or a menu, after a dwell
```

Buttons are `left`, `right`, `middle`, `scroll-up`, `scroll-down`,
`scroll-left`, `scroll-right`, plus `hover`, and the double and triple
clicks `double-left`, `triple-left`, `double-right`, `triple-right`,
`double-middle`, `triple-middle`. A binding is one action or a list:

| action | does |
|---|---|
| `verb` | a named action the module implements; a bare string is shorthand; `args` passes words to it |
| `run` | spawn a command, string or argv list |
| `notify` | send a desktop notification |
| `set` | toggle a user state |
| `cycle` | step through user states: none, first, ..., last, none |

Shipped bindings are plain `on:` entries in the defaults file. Binding the
same button replaces the shipped one; binding it to `~` removes it.
Unknown verbs are config errors.

A click fires when the button comes back up, and only over what it went
down on: dragging off before letting go cancels it. Hover and pressed
styling still follow the button down.

Double and triple clicks need kitty 1.0 or newer; with an older one pawbar
logs a warning and they never fire. Where they are bound, a single click
waits out the double click interval, counted from its press, so it does
not fire on the way to a double. A double fires on its second press, or,
when a triple is also bound, once the interval passes without a third. The
interval is kitty's `click_interval` from `kitty.overrides` or kitty.conf;
when neither sets it pawbar uses 400ms and tells kitty to do the same.
Buttons without double or triple bindings never wait.

A `hover` action may carry a `delay`, the time the pointer has to rest on
the module before it runs. Leaving earlier calls it off. Actions that open
a menu default to `250ms`, everything else to none. Only a module's
`hover` takes one; on a button or a group it is a config error.

### Menus on hover

```yaml
bar:
  menus:
    switch_on_hover: true
right:
  - mpris: { on: { hover: menu } }
  - clock: { on: { hover: calendar } }
```

**A hovered menu is a peek.** It opens centred on its module,
leaves the keyboard with whatever you were typing into, and closes 300ms
after the pointer has left both it and its module. Moving on to another module with
a hover menu switches at once.

**A clicked menu is a commitment.** Click the module with a button bound
to the same menu and the hovered one stays: it takes the keyboard, and
closes on Esc, a second click, or a click anywhere else. Other buttons do
their job and leave the menu as it was. Hovering does not displace a
clicked menu.

Unless `bar.menus.switch_on_hover` is on. Then a menu you clicked open
follows the pointer to every module that binds one, `hover` binding or
not, the way menu bars have behaved since 1984. It shows the menu on the
button that opened the first, else on `left`, `right` or `middle`, in that
order. Tray items keep out of it: their menus belong to the applications.

A module whose `hover` opens a menu does not show its tooltip. They would
be fighting over the same spot.

### Where menus open

```yaml
bar:
  menus:
    align: { click: pointer start, hover: module center }   # the default
    # align: module center                                  # one for both
right:
  - mpris: { on: { right: { verb: menu, align: module end } } }
```

An `align` is two words, in this order: what the menu lines up with, and
which part of the menu does the lining up.

| First word | Lines up with |
|---|---|
| `pointer` | the pointer |
| `module` | the module, or the item under the pointer in modules made of items, such as the tray |
| `bar` | the whole bar, whichever module was asked |

| Second word | Which part |
|---|---|
| `start` | the menu's left edge, on that thing's left edge |
| `center` | the middle, on the middle |
| `end` | the right edge, on the right edge |

On a bar at the left or right of the screen, `start` is the top and `end`
is the bottom.

`bar.menus.align` takes one of these, or a mapping with `click` and `hover`;
leave one out and it keeps its default. An `align` on a binding overrides
it for that menu, and is a config error on anything that opens none. The
tray's menus have no binding, so they go by `click`.

**An align is a wish, not a guarantee.** A menu that would hang off the
monitor is pushed back onto it. Submenus open beside their parent and heed
none of this.

Clicking a hovered menu to keep it leaves it where it is, whatever `click`
says. A menu moved by `switch_on_hover` was clicked open once and goes by
`click`.

`bar.menus.margin` keeps menus and tooltips off the monitor's left and right
edges, `12px` unless you say otherwise. It takes a [length](#lengths-and-boxes)
for both, or a mapping with `menu` and `tooltip`:

```yaml
bar:
  menus:
    margin: 0                        # flush, both of them
    # margin: { menu: 0, tooltip: 8px }
```

**It is not a gap to the bar.** Menus sit against the bar, tooltips 4px off it,
and no margin will talk either out of it. On a bar at the left or right of the
screen it keeps them off the top and bottom instead.

Think twice before pairing `bar` with `hover`. The menu may open half a
monitor away, and you have 300ms to get there.

# Complex scripts

**Who draws the ink?** `bar.text.rasterize` sets the division of labor
between pawbar and kitty. Each level includes the preceding one.

| Value | What pawbar draws |
|---|---|
| `false` | No text whatsoever. Even the tricky bits go to kitty. Leave the boolean unquoted. |
| `complex` | Runs in the scripts listed below. |
| `layout` (default) | Also module fonts, supported icon glyphs, text with pixel padding, and text whose position falls between cells. |
| `full` | All eligible module text, down to the last ASCII digit. |

In `layout`, kitty draws ordinary text aligned to a cell. Put a 3px
gap before it and pawbar may have to draw the next label too. Get
back onto a cell boundary and kitty takes over again.

Explicit `text_size` uses kitty's text sizing protocol at every level.
Its anchor snaps to a cell, even in [pixel layout](#lengths-and-boxes).
Tray images remain images.

A terminal cell grid cannot hold Devanagari and its neighbours. Their
marks reorder, stack and join, and the spacing ones carry real width that
every terminal width table scores as zero, so the terminal allots a
fraction of the columns the text needs and overlaps the rest. kitty gives
`विकिपीडिया` five cells, eighty pixels, for a hundred and thirty eight
pixels of ink. No font and no width pinning fixes that: the cell count is
the contract with every program, and the text does not fit it.

So pawbar shapes those scripts itself and draws them as a graphic at
the terminal's own em and baseline. On the grid, blank columns under
the ink keep their background, underline and clicks.
Truncation cuts at cluster boundaries, so a matra is never stranded from
its base, and the ellipsis is drawn inside the image, flush against the
ink.

Covered: Devanagari, Bengali, Gurmukhi, Gujarati, Oriya, Tamil, Telugu,
Kannada, Malayalam, Sinhala, Thai, Lao, Khmer, Myanmar, Tibetan, Arabic,
Hebrew, Syriac and Thaana. At `complex`, kitty gets the rest, including
Latin, Greek, Cyrillic, CJK, Hangul, emoji, box drawing and Nerd Font
glyphs.

Nothing here normally needs setting. pawbar asks kitty for the cell size,
em and baseline it draws at, which honours your `kitty.conf` including
`include` and `symbol_map`; `symbol_map` is how you pick the font a script
is drawn in. `bar.font` pins the family on the panels instead, and
`bar.text.baseline_nudge` is the escape hatch for when kitty cannot be
asked and the derived baseline lands a pixel out.

Menus are not covered. They draw through the terminal, so complex scripts
look there the way they do in any terminal.

# Processes and memory

Every bar and menu is a kitty panel, and all of them live in one kitty
instance that pawbar starts and owns. One pawbar process draws every one
of them. Each panel runs `pawbar-hold`, about a kilobyte of static binary
whose only job is to keep the panel's terminal open. So the bill is one
kitty, one pawbar, and a few megabytes of kitty per panel on screen.

```yaml
bar:
  kitty:
    config: inherit    # inherit | none | /path/to/kitty.conf
    overrides: []      # extra kitty -o settings
    command: kitty     # the kitty binary
  menus:
    target: 2          # warm panels one monitor wants
    max: 4             # cap for the whole desktop; omit to work it out
```

| key | meaning |
|---|---|
| `kitty.config` | `inherit` reads your `kitty.conf`, so menus get your fonts; `none` uses kitty's built-in defaults, faster to start and nothing like your terminal; or a path |
| `kitty.overrides` | `-o` settings for the instance. Panels sharing one kitty cannot carry their own, so anything a bar or menu needs goes here |
| `kitty.command` | the kitty binary, for running a source build next to the packaged one |

Menus are where the memory goes. Spawning a panel is slow enough to feel,
so pawbar keeps a few warm and off-screen: a menu opens instantly out of
the pool, and closing it parks the panel instead of throwing it away.

`menus.target` is how many warm panels one monitor wants: two, so a menu
and the submenu behind it both open instantly. `menus.max` caps the
desktop, because a panel is pinned to the monitor it was created on, so
covering every monitor means paying for every monitor.

The monitor the pointer is on, or the one a menu last opened on, is filled
to `target` first; what is left hedges the others one panel at a time.
Two monitors, `target: 2`:

| `max` | 0 | 1 | 2 | 3 | 4 | 5+ |
|---|---|---|---|---|---|---|
| pointed at | 0 | 1 | 2 | 2 | 2 | 2 |
| the other | 0 | 0 | 0 | 1 | 2 | 2 |

Omitting `max` gives `target + monitors - 1`: a full chain where you are
pointing and one panel everywhere else, so every bar's first menu opens
warm. `max: 0` turns pooling off; menus still open, they just pay the
spawn every time. Panels in use count against `max`, so it caps the panels
that exist, not just the idle ones.

> [!NOTE]
> Arrow Lake GPUs on wlroots compositors can crash the shared kitty. See
> the [FAQ](/docs/faq).

# Hot reload

Save the file and:

- unchanged entries keep running untouched,
- a changed entry is reconfigured in place when the module supports it,
  restarted otherwise,
- theme changes restyle everything without restarts,
- a file that fails to parse is ignored, the last good config stays, and
  the error is logged.

Matching is positional, so moving an entry can restart it and the entries
it moved past. Give an entry an `id:` and it is matched by that instead, keeping
its state through any move, even to another side:

```yaml
- mpris: { id: player }
```

`bar.shaders`, `bar.kitty` and `bar.menus` are read once at startup and
need a restart. Edits to your own `kitty.conf` are picked up live.

That's the whole file format. If something in here lied to you, the
[edit link](https://github.com/nekorg/pawbar/edit/main/docs/docs/configuration.md)
is right there.
