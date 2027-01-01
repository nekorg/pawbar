# Writing an effect

An effect is one file written in [Slang](https://shader-slang.org), a shader language
similar to HLSL. The file goes into the folder `effects` next to `pawbar.yaml`, or into the
folder set as [`effects_dir`](/docs/effects#enabling). The name of the file without `.slang` is the name of
the effect in the config. It starts with a lowercase letter and contains only lowercase letters,
digits and single underscores.

A file with the name of a [built-in effect](/docs/effects#built-in-effects) replaces that effect.

## Example

This effect draws a line at the bottom of a module while the pointer is on it. Save it as
`effects/underline.slang` to replace the [built-in underline](/docs/effects#underline):

```hlsl
#language slang 2026
import pawbar_v1;

struct Params {
    [Default(4)] [Range(1, 16)] float height;
    [Color("@accent")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    float middle = (c.rect.x + c.rect.z) / 2;
    float reach = (c.rect.z - c.rect.x) / 2 * c.hover;
    if (c.rect.w - c.px.y > p.height)
        return color;
    if (abs(c.px.x - middle) > reach)
        return color;
    return float4(p.tint.rgb, 1);
}
```

The config uses it like a built-in effect:

```yaml
bar:
  shaders: true

theme:
  vars: {accent: "#7aa2f7"}

left:
  - clock:
      effects: {glow: false, underline: {height: 4}}
```

![The pointer moves over three modules, and under each of them a blue line grows from the middle to both sides](/shots/own-underline.webp)

The two parts that every effect needs are:

- `struct Params` with the [parameters](#params-types-and-attributes) that can be set in the
  config. It can be empty.
- `draw()`, which kitty runs for every pixel of the module. `color` is the pixel as it was
  before the effect, `c` is the [context](#context), and the return value is the new pixel.

The first two lines are only for editors with Slang support. pawbar adds them itself, so the
other examples on this page don't have them.

`color` and the return value are linear RGB with premultiplied alpha, so `rgb` is already
multiplied by `a`. Color parameters are linear RGB too, but not premultiplied. To put a color
over a pixel, use `lerp(color, float4(p.tint.rgb, 1), k)`, where `k` is the opacity. This also works on
a transparent bar.

## Testing

`pawbar shaders warmup` compiles the effects used in the config and prints the errors, with
the file and the line. With `--all`, it compiles every file in the folder. `--no-kitty` skips
filling kitty's shader cache, which makes it faster:

```sh
pawbar shaders warmup --all --no-kitty
```

A changed effect is loaded when pawbar is restarted.

## Parameters {#params-types-and-attributes}

The fields of `Params` have one of these types:

| Type | Value in the config |
|---|---|
| `float`, `int`, `uint` | a number |
| `bool` | `true` or `false` |
| `float2` to `float4`, also with `int`, `uint` and `bool` | a list of numbers |
| `float3` or `float4` with `[Color]` | a [color](/docs/styling#colors) |
| `Bulk` | can't be set in the config, only by a [plugin](/docs/plugin-protocol#effects) or a module |

Attributes are written in front of a field:

| Attribute | What it does |
|---|---|
| `[Default(v)]` | default value, for every component of a vector; `0` without it, or `lo` with `[Range]` |
| `[Range(lo, hi)]` | values outside of the range are set to its nearest end |
| `[Color("#rrggbb")]` | default color, also with an alpha as `#rrggbbaa`, or a theme variable such as `[Color("@accent")]` |
| `[Max(n)]` | size limit of a `Bulk` in bytes, `256` by default and at most `16384` |

A color has the alpha `0` if it has no default, or if the theme variable doesn't exist. The built-in
effects use the text color in this case:

```hlsl
float3 rgb = p.tint.a > 0 ? p.tint.rgb : c.fg.rgb;
```

`Bulk` is a list of bytes, for example the bars of an audio visualizer. `p.data.len` is the
number of bytes. `c.byte_at(p.data, i)` returns a byte as a number from `0` to `255`, and
`c.unorm_at(p.data, i)` as a number from `0` to `1`. Both return `0` after the end.

Without [persist support](/docs/effects#persist-support), the `Bulk` data of all effects on a bar can take about
3 bytes for each pixel of the bar's width. If it's more, the largest `Bulk` is left out. Its `len` is then `0`,
and a warning is written to the log.

All parameters together can take 1024 bytes, 4 for each component and each `Bulk`.

## Context

`Ctx` contains the position of the pixel, the size of the module and the state of the
pointer. All positions are in pixels of the screen, counted from the top left corner of the bar.

![A bar with three modules. c.size is the size of the whole bar, c.rect.xy the top left corner of the middle module, c.rect.zw its bottom right corner, and the margin a dashed box around it](/shots/own-coords.png)

| Member | Type | Value |
|---|---|---|
| `c.px` | `float2` | center of the current pixel |
| `c.rect` | `float4` | the module, from `xy` at the top left to `zw` at the bottom right |
| `c.pad_px` | `float2` | left and right padding of the module, which is part of `c.rect` |
| `c.size` | `float2` | width and height of the bar |
| `c.mouse` | `float2` | the pointer; stays at the last position after it has left the bar |
| `c.hover`, `c.press` | `float` | `0` to `1`, animated when the pointer enters or leaves, and on press and release |
| `c.state` | `uint` | hover and press without animation, as the bits `HOVER` and `PRESS` |
| `c.fg`, `c.bg` | `float4` | text and background color of the bar |
| `c.time` | `float` | seconds, starts over every hour |
| `c.dt` | `float` | seconds since the last frame |
| `c.triggered` | `float` | seconds since the last [trigger](#animation), at most `65.535` |
| `c.since` | `float` | seconds since the last trigger, hover or press; only since the trigger with `[Trigger]` |
| `c.paused` | `bool` | `true` while [animations are paused](/docs/effects#pausing-animations); `c.time` is `0` then |
| `c.clip` | `float` | shape of the background, see [Backgrounds](#backgrounds) |
| `c.backdrop` | `float4` | the background under the text at this pixel, if a background effect is used |
| `c.active_rect`, `c.hover_rect` | `float4` | the active item and the item under the pointer, see [Items](#items) |
| `c.has_active`, `c.has_hover` | `bool` | if there is such an item |

These functions read other pixels. `p` is a position like `c.px`:

| Function | Returns |
|---|---|
| `c.sample(p)` | the bar without effects, except for background effects |
| `c.sample_backdrop(p)` | only the background effects |
| `c.history(p)` | an older image of the bar, see [History](#history) |
| `c.pixels(p)` | the stored pixel of this effect, see [Stored pixels](#stored-pixels) |

In a menu or tooltip, `c.rect` is the whole menu or tooltip.

`draw()` only runs for pixels inside of `c.rect`. `[Margin(px)]` in front of `struct Params` extends
this by up to 255 pixels on every side, for example for a shadow.

## Animation

The bar is only redrawn if something on it changes, which includes `c.hover` and `c.press`.
Effects that move for another reason need an attribute in front of `struct Params`:

| Attribute | When the bar is redrawn |
|---|---|
| `[Animated]` | all the time while the effect is visible |
| `[Trigger(ms)]` | for `ms` after a trigger; the effect is only drawn during this time |
| `[Linger(ms)]` | for `ms` after a trigger; the effect is always drawn |

`ms` is a number from `1` to `60000`. `[Trigger]` can't be combined with the other two.

`[Animated]` uses more power, so it's best used in a state. The custom effect `battery_pulse` fades the
module to a color and back:

```hlsl
[Animated]
struct Params {
    [Default(1)] [Range(0.1, 5)] float speed;
    [Color("#f7768e")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    float k = 0.5 - 0.5 * cos(c.time * p.speed * 6.2832);
    return lerp(color, float4(p.tint.rgb, 1), 0.6 * k);
}
```

```yaml
- battery:
    states:
      critical:
        effects: {battery_pulse: true}
```

![The background of a battery module at 8 percent fades to red and back once per second](/shots/own-pulse.webp)

An effect is triggered when a state adds it, and once at the start if it's always in
the config. Modules and [plugins](/docs/plugin-protocol#trigger) can also trigger their own effects. With `[Trigger]`, `c.since`
starts at `0` with each trigger. The effect `sweep` moves a light over the module once:

```hlsl
[Trigger(600)]
struct Params {
    [Color("@accent")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    float t = c.since / 0.6;
    float x = lerp(c.rect.x - 40, c.rect.z + 40, t);
    float k = 0.7 * smoothstep(40, 0, abs(c.px.x - x));
    return lerp(color, float4(p.tint.rgb, 1), k);
}
```

```yaml
- volume:
    states:
      muted:
        effects: {sweep: true}
```

![The volume is muted twice, and each time a blue light moves over the module once](/shots/own-sweep.webp)

## State {#persistent-state-and-update}

Parameters change from one frame to the next without a transition. The fields of `struct State`
are stored between frames, so they can be animated. `draw()` receives them as its fourth argument.
The effect `level` fills the module up to a value:

```hlsl
struct Params {
    [Color("@accent")] float4 tint;
};

struct State {
    [Target(80)] [Range(0, 1)] float value;
};

float4 draw(float4 color, Ctx c, Params p, State s) {
    if (c.px.x > lerp(c.rect.x, c.rect.z, s.value))
        return color;
    return lerp(color, float4(p.tint.rgb, 1), 0.4 * c.clip);
}
```

Fields with `[Target]` or `[Set]` are set like parameters:

```yaml
- volume:
    effects:
      meter: false
      level: {value: "{percent / 100}"}
```

![The volume changes in steps, and the blue area behind it moves smoothly to each new value](/shots/own-level.webp)

The attribute of a field defines how it changes:

| Attribute | Value of the field |
|---|---|
| `[Target(ms)]` | moves to the value that was set; the distance halves every `ms`, from `1` to `60000` |
| `[Set]` | takes the value once each time it's set; `update()` can change it afterwards |
| `[Age("field")]` | seconds since another field with `[Target]` or `[Set]` was set, at most `65.535` |
| none | only changed by `update()` |

- The type is `float` or `float2` to `float4`, and only `float` with `[Age]`.
- A field is stored with 16 bits in its `[Range]`, which is `0` to `1` by default.
- `[Default]` sets the first value. Without it, that's the lower end of the range.
- An effect can have 64 components in `State`, and all effects on a bar together 1024. `[Age]` doesn't count.

### `update()`

`update()` runs once per frame and returns the new state. The effect `hold` fills the
module while the mouse button is pressed:

```hlsl
struct Params {
    [Color("@accent")] float4 tint;
};

[Settle(1500)]
struct State {
    float held;
};

State update(State s, Ctx c, Params p) {
    float dt = min(c.dt, 0.05);
    bool pressed = (c.state & PRESS) != 0u;
    s.held = saturate(s.held + (pressed ? dt : -3 * dt));
    return s;
}

float4 draw(float4 color, Ctx c, Params p, State s) {
    if (c.px.x > lerp(c.rect.x, c.rect.z, s.held))
        return color;
    return lerp(color, float4(p.tint.rgb, 1), 0.5);
}
```

![A module is pressed for a longer time and fills from left to right, then empties after the release](/shots/own-hold.webp)

- `[Settle(ms)]` in front of `State` is the time for which the bar is redrawn after a
  hover, a press or a new value, from `1` to `60000`. An effect with `update()` needs either this or `[Animated]`.
- `c.dt` can be several seconds if nothing was drawn for a while, so it should be limited as in the example.

`update()`, stored pixels and the history need [persist support](/docs/effects#persist-support), so a kitty version newer than 0.51.1.
Without it, effects with `update()` or stored pixels are left out, and `[Target]`, `[Set]` and `[Age]` are
calculated on the CPU.

## Stored pixels

With `[Pixels]`, an effect stores a value for every pixel of the module. `pixels()` returns
the new value of a pixel, and `prev` is the old one. `draw()` reads it with `c.pixels()`. The effect
`trail` stores where the pointer was:

```hlsl
[Pixels] [Animated]
struct Params {
    [Color("@accent")] float4 tint;
};

float4 pixels(float4 prev, Ctx c, Params p) {
    float heat = prev.r * exp2(-c.dt / 0.3);
    float d = distance(c.px, c.mouse);
    float near = c.hover * smoothstep(24, 4, d);
    return float4(max(heat, near), 0, 0, 1);
}

float4 draw(float4 color, Ctx c, Params p) {
    float heat = c.pixels(c.px).r;
    return lerp(color, float4(p.tint.rgb, 1), heat);
}
```

![The pointer moves over the clock in a zigzag and leaves a blue trail that fades out](/shots/own-trail.webp)

- The effect also needs `[Animated]`, `[Trigger(ms)]` or `[Settle(ms)]`. Without a `State`, `[Settle]` is written in front of `Params`.
- If there is a `State`, it's the fourth argument of `pixels()`.
- Each of the four components can store `0` to `1`. The color components should not be used with an alpha of `0`, because they are lost.
- The stored image has the full width but half of the height, and only covers the rows of text. The
  space above and below them, which a bar has if its `height` is larger than the text, always returns `0`.

## History

With `[History(ms)]`, `c.history()` returns an older image of the bar. The bar is mixed into
it on every frame, and the difference between both halves every `ms`, from `1` to `60000`. The effect
`afterglow` shows the previous text for a moment:

```hlsl
[History(400)]
struct Params {
    [Color("@accent")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    float old = c.history(c.px).g;
    float k = saturate(old - color.g);
    return lerp(color, float4(p.tint.rgb, 1), k);
}
```

![A song title changes three times, and the previous title stays visible in blue for a moment](/shots/own-afterglow.webp)

- There is one history per bar. If several effects use it, the longest time applies to all of them.
- It covers the same part of the bar as stored pixels, and can't be combined with `[Pixels]`.
- Without persist support, it's transparent.

## Backgrounds

`[Stage]` in front of `struct Params` sets when an effect is drawn:

| Stage | Drawn |
|---|---|
| `[Stage("bg")]` | under the text |
| `[Stage("bg_post")]` | under the text, after all `bg` effects; `color` contains their result |
| `[Stage("fx")]` | over the text, the default |
| `[Stage("fg")]` | over the text, after all `fx` effects |

Within a stage, effects on groups are drawn before the ones on modules. The ones in `bar.effects` are
drawn first under the text, and last over it.

An effect in the stage `bg` can also have a function `mask()`. It returns `1` inside of the shape
and `0` outside, and the state is its third argument if there is one. The effect `card` draws a
rounded background:

```hlsl
[Stage("bg")]
struct Params {
    [Default(16)] [Range(0, 64)] float radius;
    [Color("#2f3549")] float4 fill;
};

float mask(Ctx c, Params p) {
    float2 middle = (c.rect.xy + c.rect.zw) / 2;
    float2 size = (c.rect.zw - c.rect.xy) / 2 - float2(0, 6);
    float2 q = abs(c.px - middle) - size + p.radius;
    float d = length(max(q, 0)) + min(max(q.x, q.y), 0);
    return smoothstep(0.75, -0.75, d - p.radius);
}

float4 draw(float4 color, Ctx c, Params p) {
    return lerp(color, float4(p.fill.rgb, 1), mask(c, p));
}
```

![Three modules with rounded backgrounds, the second one in blue and the third one with a smaller radius](/shots/own-card.png)

Other effects on the same module receive the mask as `c.clip`, in the stage `fx`. If the module
has no mask, it's the one of its group or of the bar, and `1` without any. An effect that multiplies its
opacity by `c.clip` stays inside of the shape, like `level` [above](#persistent-state-and-update):

![Two modules with a rounded background and a blue level. The level of the first one covers the corners, the level of the second one follows the shape](/shots/own-clip.png)

On the left is the same effect without `c.clip`.

## Items

An effect on a group, or on a module with items such as `ws`, can read the position of the
active item in `c.active_rect` and of the item under the pointer in `c.hover_rect`. When another item becomes
active, the rectangle moves there with a spring animation. The effect `follow` draws a line under it:

```hlsl
struct Params {
    [Color("@accent")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    float4 r = c.active_rect;
    if (!c.has_active || c.rect.w - c.px.y > 6)
        return color;
    if (c.px.x < r.x || c.px.x >= r.z)
        return color;
    return float4(p.tint.rgb, 1);
}
```

```yaml
- ws:
    effects: {follow: true}
    item:
      effects: {spring: false}
```

![The active workspace changes four times, and a blue line moves to it](/shots/own-follow.webp)

## Fullscreen reveal

An effect can also be the animation of the [fullscreen reveal](/docs/bar#fullscreen-reveal). It's drawn over the
whole bar, and these parameters are set during the animation:

| Parameter | Type | Value |
|---|---|---|
| `progress` | `float` | `0` is hidden and `1` is visible; linear, and goes back to `0` when the bar is hidden |
| `origin` | `float` | horizontal position of the pointer, from `0` at the left end of the bar to `1` at the right end |
| `hiding` | `bool` | `true` while the bar is being hidden |

The effect `curtain` opens the bar to both sides, starting at the pointer:

```hlsl
[Stage("fg")]
struct Params {
    [Range(0, 1)] float progress;
    [Range(0, 1)] float origin;
    bool hiding;
};

float4 draw(float4 color, Ctx c, Params p) {
    float reach = p.progress * max(p.origin, 1 - p.origin);
    if (abs(c.px.x / c.size.x - p.origin) > reach)
        return float4(0);
    return color;
}
```

```yaml
bar:
  shaders: true
  fullscreen_reveal:
    effect: curtain
    duration: 400ms
```

![The pointer reaches the top of a fullscreen window, and the bar opens from there to both sides](/shots/own-curtain.webp)

The built-in animations are the files `reveal.drop.slang` and `reveal.slide.slang` in the
[source](https://github.com/nekorg/pawbar/tree/main/internal/effects/builtin), next to all other built-in effects.

## Errors

At startup, every effect is compiled separately. If one of them has an error or breaks one of the
rules on this page, it's left out, and the other effects still work. The error is in the log, and a
notification contains the names of the effects that were left out. Compiler warnings count as errors.

Made something pretty? Send a PR. Made something that hurts to look at? Send that too.
