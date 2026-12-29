# All options

This page lists every key of the config with its default. The other pages explain them
with examples, and each section here links to the matching one.

Options that belong to a single module, such as `tick` on the clock, are listed with that
[module](#options-of-each-module).

How to write a duration, a length, a box or a color is in
[Values](/docs/configuration#values).

## Top level

| Key | What it contains |
|---|---|
| `bar` | [settings of the bar](#bar) |
| `theme` | [variables and shared styles](#theme) |
| `left`, `middle`, `right` | lists of [modules](#module-entries), [groups](#group) and [joins](#join) |
| `outputs` | changes for single monitors, by name; each can have `bar`, `theme`, `left`, `middle` and `right`, see [Per-output overrides](/docs/bar#per-output-overrides) |

## `bar`

Explained in [Bar and monitors](/docs/bar).

| Key | Values | Default | What it does |
|---|---|---|---|
| `bg` | color, color with opacity, `transparent` | from kitty | background of the bar |
| `opacity` | `0` to `1` | from kitty | opacity of the background |
| `font` | name or [mapping](#font) | from kitty | [font](/docs/bar#font) of the bar, menus and tooltips |
| `effects` | [effects](/docs/effects) | none | effects over the whole bar |
| `outputs` | name, list of names, `all`, `none` | `all` | the [monitors](/docs/bar#monitors) that get a bar |
| `exit_without_monitors` | `true`, `false` | `false` | exit when no monitor is left |
| `strict` | `true`, `false` | `false` | don't start with [errors](/docs/configuration#errors) in the config |
| `defaults` | `true`, `false` | `true` | use the [defaults](/docs/configuration#defaults) of the modules |
| `layout` | [mapping](#bar-layout) | | position, size and spacing |
| `overflow` | [mapping](#bar-overflow) | | what happens when the modules don't fit |
| `fullscreen_reveal` | `true`, `false`, [mapping](#bar-fullscreen-reveal) | `false` | show the bar over fullscreen windows |
| `motion` | [mapping](#bar-motion) | | how fast effects react to the pointer |
| `scroll` | [mapping](#bar-scroll) | | touchpads and wheels |
| `menus` | [mapping](#bar-menus) | | how and where menus open |
| `shaders` | `true`, `false`, [mapping](#bar-shaders) | `false` | turn on effects |
| `kitty` | [mapping](#bar-kitty) | | the kitty that draws the bar |
| `text` | [mapping](#bar-text) | | how text is drawn |

### `bar.layout`

Explained in [Position and size](/docs/bar#position-and-size) and
[Separators and gaps](/docs/arranging#separators-and-gaps).

| Key | Values | Default | What it does |
|---|---|---|---|
| `edge` | `top`, `bottom`, `left`, `right` | `top` | edge of the monitor the bar is on |
| `height` | cells or pixels, at least 1 | same as `rows` | thickness of the bar |
| `rows` | `1` to `8` | `1` | rows of text |
| `margin` | box | `0` | space between the bar and the edges of the monitor |
| `exclusive_zone` | `auto`, `none`, pixels, `-1` | `auto` | [space kept free of windows](/docs/bar#reserved-space) |
| `gap` | length, can be negative | `0` | space between modules |
| `separator` | text or [mapping](#separator) | none | drawn between modules |
| `gap_hit` | `0` to `1` | `1` | how much of the gap reacts to the mouse |

### `bar.overflow`

Explained in [Overflow](/docs/bar#overflow).

| Key | Values | Default | What it does |
|---|---|---|---|
| `priority` | list of `left`, `middle` and `right` | `[right, left, middle]` | which part keeps its content, most important first |
| `ellipsis` | text, `false`, mapping | `"…"` | marks where something was cut off |
| `ellipsis.enabled` | `true`, `false` | `true` | the same as `ellipsis: false` when it's `false` |
| `ellipsis.text` | text | `"…"` | the same as `ellipsis` with a text |
| `shrink_min` | columns, at least 1 | `3` | shortest length of elastic text |

### `bar.fullscreen_reveal`

Explained in [Fullscreen reveal](/docs/bar#fullscreen-reveal).

| Key | Values | Default | What it does |
|---|---|---|---|
| `enabled` | `true`, `false` | `true` in a mapping | turn it on or off |
| `delay` | duration | `200ms` | how long the pointer has to stay at the edge |
| `hide_delay` | duration | `250ms` | how long the bar stays after the pointer has left |
| `duration` | duration | `220ms` | length of the animation |
| `effect` | `drop`, `slide`, `none`, name of an effect, mapping | `drop` | the animation |

### `bar.motion`

Explained in [Hover and press timing](/docs/bar#hover-and-press-timing).

| Key | Values | Default | What it does |
|---|---|---|---|
| `hover_in` | duration | `45ms` | fading in when the pointer enters |
| `hover_out` | duration | `90ms` | fading out when it leaves |
| `press` | duration | `30ms` | reacting to a mouse button |
| `spring` | mapping | | movement of highlights |
| `spring.stiffness` | number above `0` | `260` | speed of that movement |
| `spring.damping` | number above `0` | no overshoot | how quickly it settles |

### `bar.scroll`

Explained in [Scrolling](/docs/mouse#scroll).

| Key | Values | Default | What it does |
|---|---|---|---|
| `smooth` | `true`, `false` | `true` | change volume and brightness in smaller steps than a whole one |
| `step` | pixels, above `0` | `60` | touchpad movement that counts as one step |
| `momentum` | `true`, `false` | `false` | keep scrolling after the fingers lift |
| `acceleration` | `0` or more | `0` | scroll further when the fingers move faster |

### `bar.menus`

Explained in [Menus on hover](/docs/mouse#menus-on-hover),
[Where menus open](/docs/mouse#where-menus-open), and for `target` and `max` in
[Processes and memory](/docs/how-it-works#processes-and-memory).

| Key | Values | Default | What it does |
|---|---|---|---|
| `switch_on_hover` | `true`, `false` | `false` | an open menu switches to the module under the pointer |
| `align` | [alignment](#menu-alignment) or mapping | | where menus open |
| `align.click` | [alignment](#menu-alignment) | `pointer start` | menus opened by a click |
| `align.hover` | [alignment](#menu-alignment) | `module center` | menus opened by hovering |
| `margin` | length or mapping | `12px` | space to the sides of the monitor |
| `margin.menu` | length | `12px` | that space for menus |
| `margin.tooltip` | length | `12px` | that space for tooltips |
| `target` | `0` or more | `2` | menu panels kept ready for one monitor |
| `max` | `0` or more | `target` + monitors - 1 | most menu panels in total |

#### Menu alignment

Two words, for example `module center`. The first is `pointer`, `module` or `bar`, and the
second is `start`, `center` or `end`.

### `bar.shaders`

Explained in [Effects](/docs/effects#enabling).

| Key | Values | Default | What it does |
|---|---|---|---|
| `enabled` | `true`, `false` | `true` in a mapping | turn effects on or off |
| `compile_all` | `true`, `false` | `false` | compile every effect at startup, not only the ones in use |
| `async` | `true`, `false` | `false` | start the bar before the effects are compiled |
| `prewarm_kitty` | `true`, `false` | `true` | with `async`, fill kitty's shader cache too |
| `prewarm_unused` | `true`, `false` | `false` | compile the other effects after startup |
| `effects_dir` | path | `effects` next to the config | folder with your own effects |
| `pause_animations` | `true`, `false`, `battery`, `power-saver`, list of the last two | `false` | when animated effects are paused |

### `bar.kitty`

Explained in [Processes and memory](/docs/how-it-works#processes-and-memory).

| Key | Values | Default | What it does |
|---|---|---|---|
| `config` | `inherit`, `none`, path | `inherit` | the `kitty.conf` to use |
| `overrides` | list of kitty settings, such as `["font_size=14"]` | none | settings on top of it |
| `command` | command or path | `kitty` | the kitty to run |

### `bar.text`

Explained in [Complex scripts](/docs/how-it-works#complex-scripts).

| Key | Values | Default | What it does |
|---|---|---|---|
| `rasterize` | `false`, `complex`, `layout`, `full` | `layout` | which text pawbar draws itself instead of kitty |
| `baseline_nudge` | pixels, `-64` to `64` | `0` | move that text up (negative) or down |

## `theme`

Explained in [Theme](/docs/styling#theme).

| Key | Values | What it does |
|---|---|---|
| `vars` | mapping of names to values | [variables](/docs/styling#variables) |
| `defaults` | [style keys](#style-keys), `states` | style of every module |
| `modules` | for each module name: [style keys](#style-keys), `states`, and `item` for `ws` and `tray` | style of every module with that name |
| `menus` | [mapping](#theme-menus) | style of menus and tooltips |

### `theme.menus`

Explained in [Menu theme](/docs/mouse#menu-theme).

| Key | Values | Default | What it does |
|---|---|---|---|
| `bg`, `fg` | color | from kitty | colors |
| `bold`, `italic`, `underline`, `dim` | `true`, `false` | `false` | text attributes |
| `opacity` | `0` to `1` | from kitty | opacity of the background |
| `padding` | box | `0` | space inside the menu |
| `max_width` | length or `"1%"` to `"100%"` | `"50%"` | widest a menu can get, in cells, pixels, or part of the monitor |
| `effects` | [effects](/docs/effects) | none | effects over menus |
| `separator` | mapping | | lines between items |
| `separator.fg` | color | dimmed text color | color of those lines |
| `states` | mapping | | style of items in a certain state |

These states take `bg`, `fg`, `bold`, `italic`, `underline` and `dim`:

| State | Default | When it applies |
|---|---|---|
| `states.hover` | gray background | the pointer is over the item |
| `states.pressed` | blue background, or the one of `states.hover` if it has one | a mouse button is held down on it |
| `states.disabled` | dim | the item can't be used |

## Module entries

These keys work on every module. Explained in
[Module entries](/docs/configuration#module-entries).

| Key | Values | Default | What it does |
|---|---|---|---|
| all [style keys](#style-keys) | | | look and text of the module |
| `states` | [mapping](#states) | | changes while something is the case |
| `on` | [mapping](#mouse-bindings) | | mouse bindings |
| `priority` | whole number | `0` | modules with a lower one get shorter first |
| `id` | name, used only once | none | recognizes the entry on a [reload](/docs/configuration#hot-reload) when it has moved |
| `defaults` | `true`, `false` | `bar.defaults` | use the module's defaults |

`ws` and `tray` have four more, for the workspaces and icons inside them. Explained in
[Workspaces and tray icons](/docs/arranging#workspaces-and-tray-icons) and
[Items](/docs/styling#items).

| Key | Values | What it does |
|---|---|---|
| `item` | [style keys](#style-keys), `states` | look of each item |
| `gap` | length | space between items |
| `separator` | text or [mapping](#separator) | drawn between items |
| `gap_hit` | `0` to `1` | how much of the gap reacts to the mouse |

### Options of each module

Each module has its own options, placeholders, states and actions:

[`backlight`](/docs/modules/backlight), [`battery`](/docs/modules/battery),
[`bluetooth`](/docs/modules/bluetooth), [`clock`](/docs/modules/clock),
[`cpu`](/docs/modules/cpu), [`disk`](/docs/modules/disk), [`exec`](/docs/modules/exec),
[`idleinhibitor`](/docs/modules/idleinhibitor), [`locale`](/docs/modules/locale),
[`mpris`](/docs/modules/mpris), [`net`](/docs/modules/net),
[`powerprofiles`](/docs/modules/powerprofiles), [`ram`](/docs/modules/ram),
[`sessioncontrols`](/docs/modules/sessioncontrols), [`tray`](/docs/modules/tray),
[`volume`](/docs/modules/volume), [`wifi`](/docs/modules/wifi),
[`window`](/docs/modules/window), [`ws`](/docs/modules/ws)

## Style keys

Explained in [Style keys](/docs/styling#style-keys). They work on modules,
items and states, and in `theme.defaults` and `theme.modules`. Groups take all of them
except `format` and `maps`.

| Key | Values | What it does |
|---|---|---|
| `fg`, `bg` | [color](/docs/styling#colors) | color of the text and the background |
| `bold`, `italic`, `underline`, `strikethrough`, `dim`, `blink`, `reverse` | `true`, `false` | text attributes |
| `padding` | box | space between the text and the edge |
| `font` | name or [mapping](#font) | font |
| `text_size` | short form or [mapping](#text-size) | larger or smaller text |
| `valign` | `top`, `center`, `bottom`, `scale`, `auto` | [vertical position](/docs/styling#vertical-position) on a bar with several rows |
| `format` | text, or a list of texts from widest to narrowest | the text, see [Format strings](/docs/format-strings) |
| `maps` | mapping of tables | [lookup tables](/docs/format-strings#lookup-tables) |
| `tooltip` | text, `false`, [mapping](#tooltip) | tooltip |
| `cursor` | [CSS name](/docs/styling#cursor) | shape of the pointer |
| `effects` | name, `none`, mapping | [effects](/docs/effects) |

### `font`

Explained in [Font](/docs/styling#font), and in [Font](/docs/bar#font) for `bar.font`.

| Key | Values | Default | What it does |
|---|---|---|---|
| `family` | name | the font of the bar | font |
| `size` | points | the size of the bar's font | size |
| `weight` | `1` to `1000` | regular | thickness; `400` is regular, `700` is bold |
| `proportional` | `true`, `false` | `false` | use the system's sans-serif font without a `family`; required for a `bar.font` that isn't monospaced |

### `text_size`

Explained in [Text size](/docs/styling#text-size), along with the short forms.

| Key | Values | Default | What it does |
|---|---|---|---|
| `scale` | `1` to `7` | `1` | multiplies the size |
| `fraction` | such as `"2/3"`, less than 1 | none | shrinks the scaled text |
| `valign` | `top`, `center`, `bottom` | `top` | vertical position of the shrunken text |
| `halign` | `left`, `center`, `right` | `left` | horizontal position of each character |
| `width` | `0` to `7` | `0` | cells for each character; `0` is its normal width |

### `tooltip`

Explained in [Tooltips](/docs/mouse#tooltips).

| Key | Values | Default | What it does |
|---|---|---|---|
| `format` | text | | what it shows |
| `delay` | duration | `250ms` | how long the pointer has to rest on the module |
| `max_width` | length or `"1%"` to `"100%"` | `48` | widest a line can get, in cells, pixels, or part of the monitor; longer lines are wrapped |
| `padding` | box | `[0, 1]` | space inside the tooltip |
| `fg`, `bg` | color | from [`theme.menus`](#theme-menus) | colors |
| `opacity` | `0` to `1` | from [`theme.menus`](#theme-menus) | opacity of the background |
| `effects` | [effects](/docs/effects) | from [`theme.menus`](#theme-menus) | effects over the tooltip |

## States

Explained in [States](/docs/styling#states). Every entry under `states` is named after a
state, which can be `hover`, `pressed`, one of the module's own, or any other name.

| Key | Values | What it does |
|---|---|---|
| all [style keys](#style-keys) | | look and text in this state |
| options of the module | | only in a module's entry, and not together with `when` |
| `when` | [expression](/docs/format-strings#expressions) | turns the state on while it's true |

## Mouse bindings

Explained in [Bindings](/docs/mouse#on-bindings). `on` can have these keys:

| Key | Runs on |
|---|---|
| `left`, `right`, `middle` | a click |
| `double-left`, `double-right`, `double-middle` | a double click |
| `triple-left`, `triple-right`, `triple-middle` | a triple click |
| `scroll-up`, `scroll-down`, `scroll-left`, `scroll-right` | scrolling |
| `hover` | the pointer being on the module |

Each of them takes an action, a list of actions, or `~` to remove the default. An action is
the name of one of the module's actions, or a mapping with exactly one of the first five keys:

| Key | Values | What it does |
|---|---|---|
| `verb` | name | runs an action of the module |
| `run` | command, or a list with its arguments | runs a command |
| `notify` | text | sends a notification |
| `set` | name of a state | turns a [user state](/docs/styling#user-states) on or off |
| `cycle` | list of states | goes through user states |
| `args` | list | arguments for `verb` |
| `delay` | duration | how long the pointer has to rest there; only for `hover`, `250ms` for menus and `0` otherwise |
| `align` | [alignment](#menu-alignment) | where the menu opens; only for actions that open one |

Bindings of a group can only use `run`, `notify`, and `toggle-drawer` if it has a drawer.

## `group`

Explained in [Groups](/docs/arranging#groups).

| Key | Values | Default | What it does |
|---|---|---|---|
| `modules` | list | | the modules in the group |
| `gap`, `separator`, `gap_hit` | same as in [`bar.layout`](#bar-layout) | from the group around it, or `bar.layout` | space between them |
| `fg`, `bg` | color | | colors |
| `bold`, `italic`, `underline`, `strikethrough`, `dim`, `blink`, `reverse` | `true`, `false` | | text attributes |
| `padding`, `font`, `text_size`, `valign`, `cursor`, `effects`, `tooltip` | same as the [style keys](#style-keys) | | look of the group |
| `priority` | whole number | `0` | for the modules inside that don't set their own |
| `on` | [mapping](#mouse-bindings) | | mouse bindings |
| `drawer` | `hover`, `click`, `true`, `false`, [mapping](#drawer) | `false` | hide all but one module |
| `id` | name, used only once | none | a name for the group; it has no effect yet |

### `drawer`

Explained in [Drawers](/docs/arranging#drawers).

| Key | Values | Default | What it does |
|---|---|---|---|
| `enabled` | `true`, `false` | `true` in a mapping | turn it on or off |
| `reveal` | `hover`, `click` | `hover` | what opens it |
| `leader` | `first`, `last` | `first` | the module that's always visible |
| `hide_delay` | duration | `400ms` | how long it stays open after the pointer leaves |

## `join`

Explained in [`join`](/docs/arranging#join). It takes a length, a text, or a mapping:

| Key | Values | Default | What it does |
|---|---|---|---|
| `gap` | length | from the group or `bar.layout` | space at this place |
| `separator` | text or [mapping](#separator) | from the group or `bar.layout` | drawn at this place |
| `gap_hit` | `0` to `1` | from the group or `bar.layout` | how much of it reacts to the mouse |

## `separator`

Explained in [Separator style](/docs/arranging#separator-style).

| Key | Values | What it does |
|---|---|---|
| `format` | text without placeholders | what's drawn |
| `padding` | box | space around it |
| `fg`, `bg` | color, `"@prev"`, `"@next"` | colors |
| `bold`, `italic`, `underline`, `strikethrough`, `dim`, `blink`, `reverse` | `true`, `false` | text attributes |
