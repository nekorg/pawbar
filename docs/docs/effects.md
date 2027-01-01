# Effects

Effects are shaders that kitty runs on the bar and its menus, for example a ripple at the
point of a click, or a highlight that slides to the active workspace. They are off by
default.

This config turns them on, and adds a rounded background and a moving light to the clock:

```yaml
bar:
  shaders: true
right:
  - clock:
      padding: [0, 2]
      effects:
        pill: {fill: "#2f3549"}
        shimmer: true
```

## Enabling

Effects need:

- `slangc`, the [Slang](https://shader-slang.org/) compiler. The package is usually called
  `shader-slang`. If it isn't on `PATH`, put the path of the binary in `SLANGC`.
- kitty 0.49 or newer. By default, `ripple`, `fade` and `spring` need a version newer
  than 0.51.1, see [Persist support](#persist-support).

Without them, pawbar turns effects off and reports the missing requirement in the log, in
a desktop notification and in `pawbar config check`.

`shaders: true` turns effects on with the default settings. A mapping changes them:

```yaml
bar:
  shaders:
    compile_all: true
    pause_animations: battery
```

| Key | Default | What it does |
|---|---|---|
| `enabled` | `true` in a mapping | turns effects on or off |
| `compile_all` | `false` | compiles every built-in effect and every one of your own at startup, not only the ones in the config |
| `async` | `false` | if the effects aren't compiled yet, starts the bar without them and adds them after compiling |
| `prewarm_kitty` | `true` | with `async`, also fills kitty's own shader cache in the background, which makes adding them faster |
| `prewarm_unused` | `false` | compiles the effects that aren't in the config after startup, which makes a later start with one of them faster |
| `effects_dir` | `effects` next to the config | folder with your own effects; a relative path starts at the folder of the config |
| `pause_animations` | `false` | pauses animated effects, see [Pausing animations](#pausing-animations) |

### Compiling and restarts

At startup, pawbar compiles all effects used in the config, including the ones in states,
menus, tooltips and the settings of single monitors, and the ones that modules use by
default. kitty then compiles the result for the GPU. This makes the first start slower.
Later starts use the caches in `~/.cache/pawbar/effects` and
`~/.cache/pawbar/shaders`, or under `$XDG_CACHE_HOME` if it's set.

`pawbar shaders warmup` fills these caches without starting a bar, for example after an
update. With `--all` it includes the effects that aren't in the config.

A [reload](/docs/configuration#hot-reload) applies changed parameters and switches between
effects that are already compiled. These changes need a restart of pawbar:

- adding an effect that wasn't in the config at startup, unless `compile_all` is on
- changing a `.slang` file in `effects_dir`; pawbar shows a notification when one changes
- changing a key of `bar.shaders` other than `pause_animations`

`bar.shaders` replaces the `custom_shaders` from your `kitty.conf`. With
`bar.shaders: false`, your `custom_shaders` also run on the bar and its menus, unless
`bar.kitty.config` is set to `none`.

### Pausing animations

While an animated effect is visible, kitty redraws the bar at every screen refresh, which
uses more power. `shimmer`, `pulse` and `loading_stripes` are the animated built-in effects.
The others only need redraws during a change, for example on hover or after a trigger.

`pause_animations` sets when animated effects are paused:

```yaml
bar:
  shaders:
    pause_animations: [battery, power-saver]
```

| Value | Animated effects are paused |
|---|---|
| `false` | never |
| `true` | always |
| `battery` | while the computer runs on battery |
| `power-saver` | while that power profile is active, according to `power-profiles-daemon` |
| a list of the last two | while at least one of them applies |

`power-saver` needs `power-profiles-daemon` and does nothing without it.

A paused effect is still drawn, but only the first frame of its animation. For `shimmer`,
this is a faint light at the left edge. Effects on hover, on click and after a change are
not paused.

## Using effects

`effects` is a [style key](/docs/styling#style-keys), so it works on modules, groups, items
and states, and in the theme. It takes one of these forms:

| Form | Example | What it does |
|---|---|---|
| name | `effects: ripple` | adds the effect with its default parameters |
| mapping | `effects: {ripple: {strength: 0.4}, fade: true, glow: false}` | adds, changes or removes effects by name; `false` or `~` removes one |
| `none`, `false` or `~` | `effects: none` | removes all effects, including `glow` and the ones the module uses by default |

### Where they apply

| Place | Area |
|---|---|
| `bar.effects` | the whole bar |
| a [group](/docs/arranging#groups) | the whole group |
| a module | the whole module, including its padding and the gaps between its items |
| [`item`](/docs/styling#items) in `ws` and `tray` | each workspace or icon separately |
| a [state](/docs/styling#states) | the same area as without the state, but only while the state is active |
| `theme.defaults`, `theme.modules` | every module, or every module of one type |
| `theme.menus` | menus, and tooltips unless they have their own `effects` |
| a [tooltip](/docs/mouse#tooltips) | that tooltip |

`glow` has some exceptions:

- In `ws` and `tray`, it's drawn on the single item under the pointer.
- In `bar.effects` and on groups, it does nothing.
- In menus, it's drawn on the hovered row, and only if it's set in `theme.menus.effects`.

All other effects cover the whole menu or tooltip, and have no hover or click animation
there.

### Merging

Effects follow the usual [merge order](/docs/configuration#merge-order), separately for each
effect and each parameter, so a state can change a single parameter. In this example, the
`muted` state changes the color of the fill, and its strength stays the same:

```yaml
right:
  - volume:
      effects:
        meter: {strength: 0.4, tint: "#7aa2f7"}
      states:
        muted:
          effects:
            meter: {tint: "#f7768e"}
```

`none` removes everything that was set before it in the merge order. Items are merged
separately from their module, so an effect that a module puts on its items is removed under
`item`:

```yaml
left:
  - ws:
      item:
        effects: {spring: false}
```

### Parameter values

| Kind | Example |
|---|---|
| number | `0.35` |
| list of 1 to 4 numbers, for a parameter with several components | `[1.0, 0.5, 0.2]` |
| `true` or `false` | `true` |
| color | `"#7aa2f7"`, `"#7aa2f780"` with opacity, a [theme variable](/docs/styling#variables) such as `"@accent"`, or a [built-in name](/docs/styling#colors) such as `"@warning"` |
| [expression](/docs/format-strings#expressions) | `"{percent / 100}"` |

Numbers outside the range of a parameter are set to the nearest allowed value.

The other [color forms](/docs/styling#colors), such as `orange`, `rgb()` and `"#fff"`, are
not supported in effects, and neither are theme variables with such a value.

An expression can use the placeholders of the module, and is evaluated again when they
change. It has to be the whole value. Expressions work on modules and items, but not on
groups or the bar. This example shows the memory usage as a fill on hover, in red above 90%:

```yaml
right:
  - ram:
      format: "RAM {percent}%"
      padding: [0, 3]
      effects:
        meter:
          level: "{percent / 100}"
          tint: "{percent > 90 ? '#f7768e' : '#7aa2f7'}"
          strength: 0.5
```

![The memory usage at 51 percent, with a blue fill over the left half of the module](/shots/effect-value.png)

Unknown effects and parameters are ignored with a warning in the log. `pawbar config check`
lists them, and also unknown color names.

## Built-in effects

`gradient`, `indicator`, `pill` and `segment` are drawn behind the text. The others are drawn over it,
so a `ripple` or `meter` with a high `strength` also tints the text. The hover and click
timing is set for the whole bar with [`bar.motion`](/docs/bar#hover-and-press-timing).

Two more effects, `drop` and `slide`, are only for the bar's animation over fullscreen windows, see
[Fullscreen reveal](/docs/bar#fullscreen-reveal). You can also
[write your own](/docs/writing-an-effect).

### Glow

A soft line of light along the bottom edge of a module on hover, which is brighter while a
mouse button is held down. All modules and items that react to the mouse have it by default.

![The pointer moves over workspaces, the volume and the clock, each has a light at its bottom edge while the pointer is on it](/shots/effect-glow.webp)

| Parameter | Default | Range | What it does |
|---|---|---|---|
| `amount` | `1` | `0`&nbsp;to&nbsp;`1` | brightness |
| `tint` | text color of the bar | color | color of the light |

To turn it off everywhere:

```yaml
theme:
  defaults:
    effects: {glow: false}
```

### Ripple

A disc that grows from the point of a click until it covers the module. It starts to fade
when the mouse button is released. Needs [persist support](#persist-support).

![Three clicks at different places of a module, a blue disc grows from each of them](/shots/effect-ripple.webp)

| Parameter | Default | Range | What it does |
|---|---|---|---|
| `strength` | `0.28` | `0`&nbsp;to&nbsp;`1` | opacity of the disc |
| `duration` | `0.38` | `0.1`&nbsp;to&nbsp;`2` | time in seconds until it covers the module |
| `tint` | text color of the bar | color | color of the disc |

The recording uses `ripple: {tint: "#7aa2f7", strength: 0.6}`.

### Fade

A crossfade from the old content to the new one when a module changes. The old content fades
out with a half-life of 60 ms. Needs [persist support](#persist-support).

![A song title changes three times, the old title fades out while the new one fades in](/shots/effect-fade.webp)

| Parameter | Default | Range | What it does |
|---|---|---|---|
| `strength` | `1` | `0`&nbsp;to&nbsp;`1` | how much of the old content is visible during the change |

### Meter

A fill from the left edge up to the level of the module. It's shown on hover, and for `hold`
seconds after the level changes. `volume` and `backlight` use it by default and set its level.

![The volume changes in steps, a blue fill follows it and disappears, and appears again under the pointer](/shots/effect-meter.webp)

| Parameter | Default | Range | What it does |
|---|---|---|---|
| `strength` | `0.15` | `0`&nbsp;to&nbsp;`1` | opacity of the fill |
| `tint` | text color of the bar | color | color of the fill |
| `hold` | `1.5` | `0`&nbsp;to&nbsp;`3` | seconds it stays after a change; `0` shows it only on hover |
| `level` | set by `volume` and `backlight` | `0`&nbsp;to&nbsp;`1` | how far the fill reaches |

On other modules, `level` can be an [expression](#parameter-values). The fill is then only
shown on hover. The recording uses `meter: {tint: "#7aa2f7", strength: 0.5}`.

### Spring

The workspace that becomes active expands from its center, overshoots its width by a few
pixels and returns to it. The animation takes 450 ms. `ws` uses `spring` by default, and on
other modules it does nothing. Needs [persist support](#persist-support).

![The active workspace changes four times, its background expands from the center each time](/shots/effect-spring.webp)

| Parameter | Default | Range | What it does |
|---|---|---|---|
| `amount` | `1` | `0`&nbsp;to&nbsp;`1` | how visible the movement is |
| `tint` | color at the edge of the workspace | color | color of the part outside the normal width |

### Indicator

A rounded highlight behind the active item. When another item becomes active, the highlight
slides to it. `hover_fill` adds a second highlight for the item under the pointer. Set
`indicator` on `ws` itself or on a group, not on `item`.

![The pointer moves over the workspaces with a gray highlight following it, a click moves the blue highlight there](/shots/effect-indicator.webp)

The default background of the active workspace covers the highlight, so this example removes
it:

```yaml
left:
  - ws:
      effects:
        indicator: {fill: "#7aa2f7", hover_fill: "#3b4261"}
      item:
        padding: [0, 2]
        effects: {spring: false, glow: false}
        states:
          active: {bg: ~, fg: "#1a1b26"}
```

| Parameter | Default | Range | What it does |
|---|---|---|---|
| `fill` | `#89b4fa` | color | color of the highlight |
| `hover_fill` | none | color | color of the highlight under the pointer |
| `border` | none | color | color of the border |
| `border_width` | `1` | `0`&nbsp;to&nbsp;`8` | width of the border in pixels |
| `radius` | `-1` | `-1`&nbsp;to&nbsp;`64` | corner radius in pixels; `-1` rounds the ends completely |
| `inset_x` | `1` | `0`&nbsp;to&nbsp;`24` | space to the left and right edge in pixels |
| `inset_y` | `4` | `0`&nbsp;to&nbsp;`24` | space to the top and bottom edge in pixels |
| `opacity` | `1` | `0`&nbsp;to&nbsp;`1` | opacity of the whole highlight |

The movement is set with [`bar.motion.spring`](/docs/bar#hover-and-press-timing).

### Pill

A rounded background for a module or a group. On hover it's lighter, or has the color of
`hover_fill` if that is set. While a mouse button is held down, it's darker.

![Three modules: one with fully round ends, one with a blue border, and one with a radius of 6 that turns blue under the pointer](/shots/effect-pill.webp)

```yaml
right:
  - clock:
      padding: [0, 2]
      effects:
        pill: {fill: "#2f3549", border: "#7aa2f7"}
```

A normal background (`bg`) is a rectangle and is drawn over the pill. If the theme or the
module sets one, remove it with `bg: ~`.

With a pill on each group, the bar can be split into
[floating segments](/docs/arranging#floating-segments).

| Parameter | Default | Range | What it does |
|---|---|---|---|
| `fill` | `#24273a` | color | background color |
| `hover_fill` | none | color | background color under the pointer |
| `border` | none | color | color of the border |
| `border_width` | `1` | `0`&nbsp;to&nbsp;`8` | width of the border in pixels |
| `radius` | `-1` | `-1`&nbsp;to&nbsp;`64` | corner radius in pixels; `-1` rounds the ends completely |
| `inset_x` | `0` | `0`&nbsp;to&nbsp;`24` | space to the left and right edge in pixels |
| `inset_y` | `3` | `0`&nbsp;to&nbsp;`24` | space to the top and bottom edge in pixels |
| `opacity` | `1` | `0`&nbsp;to&nbsp;`1` | opacity of the whole background |

### Segment

A background with slanted sides. Hover, click and `bg` work the same as for `pill`.

![Three modules with slanted sides: a plain one, one with a blue border, and one that slants the other way and turns blue under the pointer](/shots/effect-segment.webp)

```yaml
right:
  - clock:
      padding: [0, 3]
      effects:
        segment: {fill: "#2f3549", slant: -10}
```

| Parameter | Default | Range | What it does |
|---|---|---|---|
| `slant` | `10` | `-32`&nbsp;to&nbsp;`32` | how far the sides lean, in pixels; a negative value leans them the other way |
| `radius` | `4` | `0`&nbsp;to&nbsp;`32` | corner radius in pixels |
| `fill`, `hover_fill`, `border`, `border_width`, `inset_x`, `inset_y`, `opacity` | same as [`pill`](#pill) | | |

### Shimmer

A diagonal band of light that moves from left to right in a loop. If the module or group
also has `pill` or `segment`, the light is limited to that shape. `shimmer` is animated all
the time, see [Pausing animations](#pausing-animations).

![A light moves over the clock, which has a rounded background, and over the date, which has none](/shots/effect-shimmer.webp)

| Parameter | Default | Range | What it does |
|---|---|---|---|
| `strength` | `0.28` | `0`&nbsp;to&nbsp;`1` | brightness of the band |
| `speed` | `0.35` | `0.05`&nbsp;to&nbsp;`4` | passes per second |
| `width` | `0.22` | `0.04`&nbsp;to&nbsp;`1` | width of the band, as a part of the module's width |
| `tilt` | `0.45` | `-2`&nbsp;to&nbsp;`2` | how far the band leans; `0` is upright |
| `hover_only` | `0` | `0`&nbsp;to&nbsp;`1` | `1` shows it only on hover, lower values show it weaker without hover |
| `tint` | `#ffffff` | color | color of the light |

### Underline

A line at the bottom of a module. To make it grow from the center on hover, use
`effects: {glow: false, underline: {hover_only: true, center_out: true}}`.

| Parameter | Default | What it does |
|---|---|---|
| `height` | `3` | thickness in pixels, from `1` to `16` |
| `color` | `"#7aa2f7"` | line color |
| `hover_only` | `false` | show the line only on hover |
| `center_out` | `false` | grow from the middle instead of fading in; applies with `hover_only` |

### Gradient

A two-color background, drawn left to right or top to bottom. Use `bg: ~` on the
module if its normal background covers the gradient.

| Parameter | Default | What it does |
|---|---|---|
| `start` | `"#7aa2f7"` | color at the left or top |
| `end` | `"#bb9af7"` | color at the right or bottom |
| `opacity` | `1` | opacity of the gradient, from `0` to `1` |
| `vertical` | `false` | draw the gradient top to bottom |

### Pulse

A tint that fades in and out repeatedly. Use it in a [state](/docs/styling#states) to
pulse only while that state is active.

| Parameter | Default | What it does |
|---|---|---|
| `strength` | `0.3` | maximum tint strength, from `0` to `1` |
| `speed` | `1` | pulses per second, from `0.1` to `5` |
| `tint` | `"#7aa2f7"` | color of the pulse |

### Outline

A hollow border inside a module. It can fade in on hover, or be enabled only in a state
such as an active workspace.

| Parameter | Default | What it does |
|---|---|---|
| `width` | `1` | line thickness in pixels, from `0` to `8` |
| `radius` | `4` | corner radius in pixels, from `0` to `64` |
| `inset` | `1` | distance from the module edges in pixels, from `0` to `24` |
| `color` | `"#7aa2f7"` | line color |
| `hover_only` | `false` | show the outline only on hover |

### Status dot

A small dot, in the top-right corner by default. Use `x` and `y` to move it to another
corner, an edge, or the center.

| Parameter | Default | What it does |
|---|---|---|
| `size` | `5` | diameter in pixels, from `2` to `24` |
| `inset` | `2` | gap from the edge in pixels, from `0` to `24` |
| `x` | `1` | horizontal position, `0` left to `1` right |
| `y` | `0` | vertical position, `0` top to `1` bottom |
| `color` | `"#9ece6a"` | dot color |

### Flash

A one-shot tint that fades out after a [trigger](/docs/writing-an-effect#animation). For
example, add it in the `muted` state to flash when the volume is muted:

```yaml
right:
  - volume:
      states:
        muted:
          effects:
            flash: {tint: "#f7768e"}
            status_dot: {color: "#f7768e"}
```

| Parameter | Default | What it does |
|---|---|---|
| `strength` | `0.4` | starting opacity, from `0` to `1` |
| `duration` | `0.3` | fade time in seconds, from `0.05` to `1` |
| `tint` | `"#ffffff"` | flash color |

### Loading stripes

Moving diagonal stripes for an operation with no known progress percentage. Use this
effect in a state that is active while the operation is running.

| Parameter | Default | What it does |
|---|---|---|
| `spacing` | `12` | horizontal distance between stripes in pixels, from `4` to `64` |
| `speed` | `1` | stripe periods per second, from `0.1` to `5` |
| `strength` | `0.22` | opacity of the stripes, from `0` to `1` |
| `tint` | `"#ffffff"` | stripe color |

### Edge fade

Fades the module's pixels to transparency at its left or right edge. This includes
the background, if visible, as well as text.

| Parameter | Default | What it does |
|---|---|---|
| `left` | `0` | left fade width in pixels, from `0` to `128`; `0` disables it |
| `right` | `12` | right fade width in pixels, from `0` to `128`; `0` disables it |

## Persist support

`ripple`, `fade` and `spring` store data on the GPU between frames, in kitty's persist
texture. Up to kitty 0.51.1, this texture always has the size of the largest kitty window
that was opened, which uses a lot of memory for a small bar. By default, pawbar only uses it
with newer versions.

Without the persist texture, `ripple` and `spring` are skipped, and `fade` changes the content
without a crossfade. The other effects work, and the animation of `meter` is calculated on
the CPU. In your own effects, `update()`, `[History]` and `[Pixels]` need persist support.

`--kitty-persist` or the variable `PAWBAR_KITTY_PERSIST` overrides this with `on` or `off`. The
default is `auto`. `on` also works with kitty 0.51.1 and older, but uses more memory.
