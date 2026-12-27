---
prev:
  text: 'Modules'
  link: '/docs/modules'
next:
  text: 'Plugins'
  link: '/docs/plugins'
---
# Shader effects

Yes, your status bar can run GPU shaders. No, nobody needed this. pawbar
runs [Slang](https://shader-slang.org/) post-processing shaders over the bar
through kitty's custom shader pipeline: a ripple where you click, a glow
under what you hover, a spring when you switch workspaces. Effects are
scoped to individual modules or interactive regions, configured in
`pawbar.yaml`, and extensible with your own `.slang` files. All of it is
off by default and costs nothing until you turn it on.

# Enabling

Turn shaders on under `bar:`:

```yaml
bar:
  shaders:
    enabled: true
    compile_all: false
    async: false
    prewarm_kitty: true
    prewarm_unused: false
    effects_dir: ""     # defaults to effects/ next to pawbar.yaml
    pause_animations: false
```

Requirements:

- `slangc` on `PATH` (from the `shader-slang` package, or point `$SLANGC` at the
  binary).
- kitty 0.49 or newer.

When either is missing, pawbar reports why in its log, in a desktop
notification, and in `pawbar config check`, then runs normally without effects.

The shorthand `shaders: true` enables shaders and uses the default
`compile_all: false`. Pawbar compiles the effects required by the startup
config, including effects used by module defaults, states, menus, tooltips,
and configured outputs. Set `compile_all: true` to compile all built-in and
user effects at startup so they can be enabled during a config reload.

| key | default | meaning |
|---|---|---|
| `compile_all` | `false` | compile every built-in and user effect, not just the ones the config uses |
| `async` | `false` | on a cold cache, start the bar without effects and switch them on once compiled, instead of waiting |
| `prewarm_kitty` | `true` | with `async`, also warm kitty's own shader cache in the background so the switch is quick |
| `prewarm_unused` | `false` | after startup, compile the effects the config does not use into the cache, so enabling one later is fast |
| `effects_dir` | `""` | where user `*.slang` files live; relative paths resolve against `pawbar.yaml` |
| `pause_animations` | `false` | when `[Animated]` effects hold still; see [Pausing animations](#pausing-animations) |

`pawbar shaders warmup` does the same compiling ahead of time, with no bar
running: run it after an upgrade or a `.slang` edit and the next start is
warm. `--all` also covers unused effects.

The first start with a new set of effects takes longer while `slangc` checks
the effects and kitty compiles the pipeline. Later starts reuse the caches
under `$XDG_CACHE_HOME/pawbar/effects` and `$XDG_CACHE_HOME/pawbar/shaders`.

Restart pawbar after changing `bar.shaders` (anything but
`pause_animations`), or a `.slang` file, or requesting an effect outside the
startup set. Parameter changes and switches between effects already in the
pipeline take effect on config reload.
Pawbar watches `effects_dir` and notifies you when a `.slang` file changes.

With `bar.shaders: false`, any `custom_shaders` in your `kitty.conf` also run
on the bar and menus. Use `bar.kitty.config: none` if they get in the way.

## Pausing animations

An `[Animated]` effect has kitty redraw the panel at every refresh of the
screen, forever, for a shine nobody has looked at since Tuesday. On battery
that is a stupid way to spend a watt. `pause_animations` says when to stop:

```yaml
bar:
  shaders:
    enabled: true
    pause_animations: [battery, power-saver]
```

| value | animations hold still |
|---|---|
| `false` | never |
| `true` | always |
| `battery` | while running on battery, according to upower |
| `power-saver` | while that profile is active, according to power-profiles-daemon |
| a list | while any of the listed states holds |

It **is** a freeze frame: `c.time` reads `0`, and `update()` and `pixels()`
do not run. It is **not** an off switch: the effect is still drawn, and
hover, press and `[Trigger(ms)]` effects carry on as if nothing happened.
An effect that is blank at time zero is therefore blank while paused. A
daemon that is not running never pauses anything. Changes apply on reload.

## Persist support

Effects that keep frame-to-frame GPU state (`update()`, `[History]`, or
`[Pixels]`) use kitty's persist texture. Older kitty versions sized that texture
to the largest window ever created, so pawbar enables persist only on kitty
1.0 or newer.

Without persist:

- `[Target]` state fields still ease smoothly on the CPU (for example `meter`).
- `c.history()` and `c.pixels()` return transparent.
- Effects using `update()` or `[Pixels]` (such as `ripple` and `spring`) are
  skipped quietly while all other effects continue to load.

# Configuring effects

Every [block](/docs/configuration#blocks) accepts an `effects:`
key, so effects work in `theme.defaults`, per module entry, and inside `states:`.

```yaml
theme:
  defaults:
    effects:
      glow: { amount: 0.8 }

middle:
  - mpris:
      effects: ripple

right:
  - volume:
      effects:
        ripple:
          strength: 0.35
          duration: 0.4
          tint: "@accent"
        meter:
          strength: 0.2
  - clock:
      effects:
        glow: false          # disable hover underline on clock
```

## Syntax

`effects:` accepts three forms:

- **Single name:** `effects: ripple` enables that effect with its default
  parameters.
- **Mapping:** `effects: { name: { param: value }, other: true, off: false }`
  enables, tunes, or disables effects by name. Setting an effect to `false` or
  `~` (null) turns it off.
- **Clear:** `effects: none`, `effects: false`, or `effects: ~` clears all
  inherited and module-attached effects (including `glow`).

Parameter values can be:

- numbers (`0.35`, `12`) and booleans (`true`, `false`),
- 1 to 4 element numeric vectors (`[1.0, 0.5, 0.2]`),
- color strings for `float3`/`float4` parameters: `#rrggbb`, `#rrggbbaa`, or a
  theme variable (`"@accent"`, `"@urgent"`).

Unknown effect names or parameters are warned once at runtime and ignored
rather than taking down the bar.

## Cascade and states

`effects:` follows the same [merge priority](/docs/configuration#merge-priority)
as other block keys: shipped defaults, `theme.defaults`, the entry, then active
`states:`. Merging is per effect and per parameter, so a state can adjust one
parameter without rewriting the rest:

```yaml
- volume:
    effects:
      meter: { strength: 0.18, tint: "@accent" }
    states:
      muted:
        effects:
          meter: { tint: "@warning" }
```

Using `effects: none` (or `false`/`~`) at a higher layer drops everything below
it in that box. An item has its own effects cascade.

## Interactive units and module-driven effects

The default `glow` follows the interactive region under the pointer.
On `ws` and `tray` that is one item. Explicit `effects` on the module
span the whole row, gaps included. For a separate effect on each
workspace or icon, use [`item.effects`](/docs/configuration#item-gaps).

Some modules attach and drive built-in effects directly from Go:

- `ws` attaches `spring` to the active workspace.
- `volume` and `backlight` attach `meter` and feed their current level into it.

Configure an attached effect where it draws. To suppress the pop use
`item: {effects: {spring: false}}` on `ws`. To suppress the meter use
`effects: {meter: false}` on `volume` or `backlight`.

# Built-in effects

| Name | Default | Persist | Description | Parameters (default, range) |
|---|---|---|---|---|
| `glow` | on interactive hover | no | Soft underline along the bottom edge, sharper and brighter on press | `amount` (`1`, `0..1`) |
| `ripple` | opt-in | yes | Material filled disc expanding from the click point across the unit | `strength` (`0.28`, `0..1`), `duration` (`0.38`, `0.1..2.0`), `tint` (foreground) |
| `fade` | opt-in | yes | Crossfade when a module's text changes, sharp at rest | `strength` (`1`, `0..1`) |
| `meter` | `volume`, `backlight` | no | Eased left-to-right fill shown while hovering and for `hold` seconds after the level changes | `strength` (`0.15`, `0..1`), `tint` (foreground), `hold` (`1.5`, `0..3`, `0` for hover only) |
| `spring` | `ws` (active) | yes | Spring pop from centre when switching workspaces | `amount` (`1`, `0..1`), `tint` (edge sample) |
| `reveal.beam` | `fullscreen_reveal` | no | Twin glowing fronts racing outward from cursor X on reveal and collapsing inward on hide | `glow` (`1`, `0..3`), `tint` (`@accent`) |
| `reveal.drop` | opt-in (`fullscreen_reveal`) | no | Liquid curtain unrolling downward from cursor X and lifting back on hide | `spread` (`0.45`, `0..0.8`), `tint` (`@accent`) |
| `reveal.holo` | opt-in (`fullscreen_reveal`) | no | Holographic chromatic split, slice jitter, and scanline sweep from cursor X | `split` (`18`, `0..48`), `tint` (`@accent`) |
| `reveal.slide` | opt-in (`fullscreen_reveal`) | no | Clean vertical slide and alpha fade from the top edge | `tint` (`@accent`) |

Fullscreen reveal shaders receive three runtime parameters during transitions:
`progress` (`0..1` linear), `origin` (`0..1` normalized cursor X), and `hiding`
(`bool`). Custom reveal `.slang` files can declare those same fields and be
selected via `bar.fullscreen_reveal.effect`.

# Writing custom effects

Drop flat `*.slang` files into the `effects/` directory next to `pawbar.yaml`
(or wherever `bar.shaders.effects_dir` points). The filename stem becomes the effect
name (`pulse.slang` is referenced as `pulse`). Giving a file the same name as a
built-in effect (such as `glow.slang`) overrides that built-in.

Valid effect names match `[a-z][a-z0-9_]*`.

## Minimal example

```hlsl
#language slang 2026
import pawbar_v1;

struct Params {
    [Default(0.25)] [Range(0, 1)] float strength;
    [Color("@accent")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    if ((c.state & HOVER) == 0u || p.strength <= 0.0)
        return color;
    float k = p.strength;
    return float4(lerp(color.rgb, p.tint.rgb * color.a, k), color.a);
}
```

`color` is the pixel as kitty drew it, in premultiplied alpha. Return the
modified premultiplied pixel. `draw()` runs only for pixels inside the module's
`c.rect` (expanded by `[Margin(px)]` if declared).

## `Params` types and attributes

Field types allowed in `struct Params` (up to 1024 bytes total):

- `float`, `int`, `uint`, `bool`, and 2 to 4 component vectors of them.
- `Bulk`: a byte slice pushed from Go, read with `c.byte_at(p.buf, i)` or
  `c.unorm_at(p.buf, i)`. Use `[Max(n)]` (default 256, max 16384 bytes).

Field attributes:

- `[Default(v)]`: numeric default (applied to every component of a vector).
- `[Range(lo, hi)]`: clamps values before they reach the shader. When
  `[Default]` is omitted, defaults to `lo`.
- `[Color("@name")]` or `[Color("#rrggbb")]`: default color for `float3` or
  `float4` fields (`#rrggbbaa` is also accepted).

Struct attributes on `Params`:

- `[Margin(px)]`: draw up to `px` pixels (`0..255`) outside `c.rect`.
- `[Animated]`: keep rendering frames continuously while the effect is visible.
- `[Trigger(ms)]`: render for `ms` (`1..60000`) after a trigger, with `c.since`
  counting from it. Mutually exclusive with `[Animated]`.
- `[Linger(ms)]`: draw as usual, and keep rendering for `ms` (`1..60000`) after
  each trigger, for effects that react to `c.triggered`. Mutually exclusive
  with `[Trigger(ms)]`.
- `[History(ms)]`: keep a fading copy of the bar with half-life `ms`
  (`1..60000`), sampled via `c.history(p)`. Needs persist.
- `[Pixels]`: keep per-pixel state inside `c.rect` plus margin, updated each
  frame by `pixels()`. Mutually exclusive with `[History]`. Needs persist.

## `Ctx` reference

| Member | Type | Meaning |
|---|---|---|
| `c.px` | `float2` | Current pixel in content pixels from top-left (pixel centers at `.5`) |
| `c.rect` | `float4` | Module bounds `(x0, y0, x1, y1)` in content pixels (`x1`, `y1` exclusive) |
| `c.size` | `float2` | Panel content area in pixels |
| `c.state` | `uint` | Bitmask: `HOVER` (`1u`) while hovered, `PRESS` (`2u`) while a non-scroll button is held |
| `c.since` | `float` | Seconds since trigger or last state change, saturating at `65.535` |
| `c.triggered` | `float` | Seconds since the last trigger, saturating at `65.535` (also when never triggered); hover and press leave it alone |
| `c.mouse` | `float2` | Pointer position in content pixels (outside `c.size` when elsewhere) |
| `c.fg`, `c.bg` | `float4` | Kitty foreground and background colors in linear RGB |
| `c.time` | `float` | Elapsed seconds (wraps every hour) |
| `c.dt` | `float` | Seconds since kitty's previous frame |
| `c.sample(p)` | `float4` | Sample kitty's rendered bar at content pixel `p` (premultiplied) |
| `c.byte_at(b, i)` | `uint` | Byte `i` of `Bulk` parameter `b` (`0` past `b.len`) |
| `c.unorm_at(b, i)` | `float` | Byte `i` of `Bulk` parameter `b` scaled to `0..1` |
| `c.history(p)` | `float4` | Fading bar history at `p` (premultiplied; transparent without `[History]` + persist) |
| `c.pixels(p)` | `float4` | Per-pixel state at `p` (premultiplied; transparent without `[Pixels]` + persist) |

## Persistent `State` and `update()`

An effect can keep per-instance scalar/vector state across frames by declaring
`struct State` and taking it as the fourth argument of `draw()`:

```hlsl
[Settle(500)]
struct State {
    [Target(120)] float shown;        // eases toward Go's value (half-life 120 ms)
    [Set] [Range(0, 10)] float peak;  // takes Go's value once per set
    [Age("peak")] float peak_age;     // read-only seconds since peak was set
    float phase;                      // shader-owned, driven by update()
};

State update(State s, Ctx c, Params p) {
    s.phase = frac(s.phase + c.dt);
    return s;
}

float4 draw(float4 color, Ctx c, Params p, State s) { ... }
```

Rules for `State`:

- Stored fields are `float` or `float2`..`float4`, quantized to 16 bits within
  `[Range(lo, hi)]` (`0..1` by default). Each component uses 1 slot (up to 64
  slots per effect, 1024 per panel).
- `[Set]` applies a Go write once on the next frame; `update()` can mutate the
  field afterward.
- `[Target(ms)]` eases toward Go's value with half-life `ms` (`1..60000`).
- `[Age("field")]` must be a scalar `float` pointing at a `[Set]` or `[Target]`
  field. It reports saturating seconds (`0..65.535`) since Go last wrote that
  field and uses no extra slots.
- Plain fields (no `[Set]`/`[Target]`/`[Age]`) are owned by `update()`.
- An effect that defines `update()` must declare `[Settle(ms)]` on `State` or
  `[Animated]` on `Params` so pawbar knows how long to keep ticking frames.

## Per-pixel state (`[Pixels]`)

Effects that need a 2D per-pixel buffer inside their own rectangle declare
`[Pixels]` on `Params` along with `[Animated]`, `[Trigger(ms)]`, or
`[Settle(ms)]`, and define `pixels()`:

```hlsl
[Pixels] [Settle(500)]
struct Params {
    [Default(1)] [Range(0, 1)] float strength;
};

float4 pixels(float4 prev, Ctx c, Params p) { ... }
float4 draw(float4 color, Ctx c, Params p) { ... }
```

If the effect also declares `State`, `pixels()` receives it as a fourth
argument (`pixels(float4 prev, Ctx c, Params p, State s)`). Read the updated
buffer inside `draw()` with `c.pixels(c.px)`.

## Validation and failure isolation

At startup, pawbar checks every `.slang` file individually with `slangc`
against every shader target your installed kitty can link (for example both
GLSL and SPIR-V on kitty 1.0). If one effect fails to compile or breaks a
contract rule, pawbar logs the compiler error, sends a notification, leaves
only that effect out, and loads the rest.

Made something pretty? Send a PR. Made something that hurts to look at?
Send that too, we have `reveal.holo` already.
