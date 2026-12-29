# Styling

Every module, group and [state](#states) takes the same set of keys for its colors, text
and spacing:

```yaml
right:
  - battery
  - volume:
      fg: "#1a1b26"
      bg: "#7aa2f7"
      bold: true
      padding: [0, 1]
  - clock: "{time:%H:%M}"
```

![Three modules, the volume in the middle has bold dark text on a blue background](/shots/style-keys.png)

The [theme](#theme) sets them for all modules at once.

## Style keys

All of them are optional. A key that isn't set takes its value from the theme, the group
or the module's defaults, in the [merge order](/docs/configuration#merge-order).

| Key | What it does |
|---|---|
| `fg`, `bg` | [color](#colors) of the text and of the background |
| `bold`, `italic`, `underline`, `strikethrough`, `dim`, `blink`, `reverse` | text attributes, `true` or `false` |
| `padding` | space between the text and the edge of the module, as a [box](/docs/bar#lengths-and-boxes) such as `[0, 1]` |
| `font` | a [different font](#font) |
| `text_size` | [larger or smaller text](#text-size) |
| `valign` | the [vertical position](#vertical-position) of the text on a bar with several rows |
| `format` | the text itself, see [Format strings](/docs/format-strings) |
| `maps` | [lookup tables](/docs/format-strings#lookup-tables) for the format |
| `tooltip` | a [tooltip](/docs/mouse#tooltips), as text or a mapping; `false` removes one |
| `cursor` | the [shape of the pointer](#cursor) over the module |
| `effects` | [shader effects](/docs/effects) |

`false` turns off an attribute that comes from somewhere else. With `bold: true` in the
theme, a module with `bold: false` is not bold.

### Colors

| Form | Example |
|---|---|
| hex, with 6 or 3 digits | `"#7aa2f7"`, `"#fff"` |
| RGB | `"rgb(122, 162, 247)"` |
| [CSS color name](https://developer.mozilla.org/en-US/docs/Web/CSS/named-color) | `orange` |
| built-in name | `"@urgent"` |
| theme variable | `"@accent"`, see [Variables](#variables) |
| neighbor color | `"@prev"`, `"@next"`, see [Neighbor colors](#neighbor-colors) |

YAML reads an unquoted `#` as the start of a comment and doesn't accept an unquoted `@`
at the start of a value, so both need quotes.

These names are built in, and most of them take their color from kitty's color scheme:

| Name | Color |
|---|---|
| `@default` | the normal text color, or no background |
| `@urgent`, `@error` | bright red (`@color9`) |
| `@warning` | bright yellow (`@color11`) |
| `@good` | green (`@color2`) |
| `@active` | bright white (`@color15`) |
| `@black` | black (`@color0`) |
| `@cool` | light blue, always `#add8e6` |
| `@special` | dark green, always `#006400` |
| `@color0` to `@color255` | that number in kitty's palette |

A theme variable with the same name replaces the built-in one in your config. The defaults
of the modules keep the built-in color, except inside a `format`, so a name of its own is
the better choice for a variable.

Module colors are always opaque. Only the background of the bar can be transparent, with
[`bar.bg` and `bar.opacity`](/docs/bar#appearance).

### Font

`font` takes the name of a font family, or a mapping:

```yaml
right:
  - clock:
      format: "{time:%A %H:%M}"
      font: {family: Adwaita Sans, weight: 700}
```

![The same clock four times: in Adwaita Sans, in bold Adwaita Sans, in a smaller size, and in the font of the bar](/shots/style-font.png)

| Key | Default | What it does |
|---|---|---|
| `family` | the font of the bar | name of the font |
| `size` | the size of the bar's font | size in points |
| `weight` | regular | from `1` (thin) to `1000` (black); `400` is regular and `700` is bold |
| `proportional` | `false` | `true` uses the system's sans-serif font when there's no `family` |

The font doesn't have to be monospaced. The font of the whole bar is set with
[`bar.font`](/docs/bar#font). `font` on a module has no effect if
`bar.text.rasterize` is set to `complex` or `false`, see
[Complex scripts](/docs/how-it-works#complex-scripts).

### Text size

`text_size` makes the text larger or smaller:

```yaml
bar:
  layout:
    rows: 2
right:
  - clock: {format: "{time:%H:%M}", text_size: 2x}
  - clock: {format: "{time:%H:%M}", text_size: {scale: 2, fraction: "2/3", valign: center}}
  - clock: {format: "{time:%H:%M}", text_size: "2/3"}
  - clock: "{time:%H:%M}"
```

![Four clocks: in double size, in two thirds of the double size, in two thirds of the normal size, and in normal size](/shots/style-text-size.png)

These are all of its keys:

| Key | Values | Default | What it does |
|---|---|---|---|
| `scale` | `1` to `7` | `1` | multiplies the size |
| `fraction` | `"1/2"`, `"2/3"`, ... | none | shrinks the scaled text to this part of its size; it has to be less than 1, and the second number can be at most 15 |
| `valign` | `top`, `center`, `bottom` | `top` | where the shrunken text is within the height of the scaled text |
| `halign` | `left`, `center`, `right` | `left` | where each shrunken character is within its width |
| `width` | `0` to `7` | `0` | cells for each character, multiplied by `scale`; `0` is its normal width |

It can also be written as a single value, with one or more of these separated by spaces:

| Short form | Same as |
|---|---|
| `2x`, `scale:2` or just `2` | `scale: 2` |
| `2/3` or `size:2/3` | `fraction: "2/3"` |
| `valign:center`, `halign:center`, `width:2` | the key with that name |

`text_size: "2x 2/3 valign:center"` is the second clock above.

The bar needs as many [rows](/docs/bar#rows) as the `scale`. On a bar with fewer rows, the
text is drawn at the normal size.

A `fraction` makes the characters smaller, but each one still takes the width it had
before, so they end up further apart. For smaller text with normal spacing, use `size`
under [`font`](#font).

### Vertical position

`valign` directly on a module is the position of normal text on a bar with several rows:

| Value | Position |
|---|---|
| `top` | the top row |
| `center` | the middle; the default, also written as `auto` |
| `bottom` | the bottom row |
| `scale` | all rows, with the text enlarged to fill them |

![Four clocks on a bar two rows high, at the top, in the center, at the bottom, and filling both rows](/shots/style-valign.png)

### Cursor

`cursor` is the shape of the pointer over the module. It takes these
[CSS names](https://developer.mozilla.org/en-US/docs/Web/CSS/cursor):

- **General:** `default`, `pointer`, `help`, `progress`, `wait`, `text`, `vertical-text`,
  `cell`, `crosshair`, `alias`, `copy`, `move`, `grab`, `grabbing`, `no-drop`,
  `not-allowed`, `zoom-in`, `zoom-out`
- **Resizing:** `n-resize`, `e-resize`, `s-resize`, `w-resize`, `ne-resize`, `nw-resize`,
  `se-resize`, `sw-resize`, `ew-resize`, `ns-resize`, `nesw-resize`, `nwse-resize`

## Theme

The `theme` section holds the style of the whole bar in one place:

```yaml
theme:
  vars:
    accent: "#7aa2f7"
    dark: "#1a1b26"
  defaults:
    padding: [0, 1]
  modules:
    clock: {bg: "@accent", fg: "@dark"}
```

![All modules have some space around them, and the clock is on a blue background](/shots/style-theme.png)

| Key | What it does |
|---|---|
| `vars` | [variables](#variables) for use in the rest of the config |
| `defaults` | style keys for every module |
| `modules` | style keys for every module with that name |
| `menus` | the colors of menus and tooltips, see [Menu theme](/docs/mouse#menu-theme) |

`defaults` and `modules` can have [`states`](#states) too. Options of a module, such as
`tick`, and its mouse bindings can't be set in the theme. They belong in the module's
entry.

A theme can be different on one monitor, see
[Per-output overrides](/docs/bar#per-output-overrides).

### Variables

A variable is a name for a value. `"@accent"` is replaced by the value of `accent`,
anywhere in `theme`, in a module or group, and in the
[inline styles](/docs/format-strings#inline-styles) of a format.

They're mostly for colors, but any value that is text works, such as the name of a font or
a length like `6px`. A variable can't refer to another variable, and `prev` and `next` are
taken by the [neighbor colors](#neighbor-colors).

## States

A state is a set of style keys that applies while something is the case. Modules turn some
states on by themselves. `volume`, for example, has `muted`:

```yaml
right:
  - volume:
      states:
        muted: {fg: "@warning", format: "muted"}
        hover: {underline: true}
```

A state only needs the keys that change. The rest stays as it is without the state.

| Kind | Turned on by |
|---|---|
| the module's own, such as `muted` or `charging` | the module; [Modules](/docs/modules) lists them for each one |
| [data states](#data-states) | a condition in the config |
| [user states](#user-states) | a mouse binding |
| `hover` | the pointer being over the module |
| `pressed` | a mouse button being held down on it |

If several are active and set the same key, the one further down in this table is used.

Many modules have some states styled in their [defaults](/docs/configuration#defaults).
`muted: ~` removes that styling.

A state in an entry can also set options of the module. This refreshes the memory usage
every second, but only while the pointer is over it:

```yaml
right:
  - ram:
      states:
        hover: {format: "{used:.2f} {unit}", tick: 1s}
```

### User states

A state with any other name does nothing until a [mouse binding](/docs/mouse) turns it on.
With `cycle`, a click switches it on and the next one switches it off again:

```yaml
right:
  - clock:
      format: "{time:%H:%M}"
      states:
        full: {format: "{time:%A %d %B, %H:%M}"}
        hover: {fg: "#7aa2f7"}
      on:
        left: {cycle: [full]}
```

![The clock turns blue under the pointer, shows the full date after a click, and the time again after another](/shots/state-click.webp)

`cycle` goes through several states if there are more in the list, for example
`{cycle: [date, full]}`.

Since any name is allowed, a misspelled one isn't an error. `muuted` is a user state that
nothing turns on.

### Data states

A state with `when` is active while its condition is true. The condition can use the
placeholders of the module, the same ones as in its format:

```yaml
right:
  - cpu:
      states:
        busy: {when: "percent > 80", fg: "@warning"}
  - volume:
      states:
        loud: {when: "percent > 100 && !states.muted", bold: true}
```

`states.muted` is whether the module's own state `muted` is active. The syntax is the same
as for [expressions](/docs/format-strings#expressions) in a format.

The condition is false while the module doesn't have a value for one of the placeholders.
If it gives something other than true or false, the state stays off, and there's a message
in the log.

Data states have a few limits:

- They can't set options of the module, only style keys.
- `set` and `cycle` can't switch them.
- They can't use [lookup tables](/docs/format-strings#lookup-tables).
- They can be in an entry or in `theme.modules`, but not in `theme.defaults`, because every
  module has diffrent placeholders.

## Items

`ws` and `tray` show several items, one for each workspace or icon. The style keys of the
module are for the box around all of them, and `item` has the ones for each single item:

```yaml
left:
  - ws:
      bg: "#3b4261"
      padding: [0, 1]
      gap: 1
      item:
        padding: [0, 1]
        states:
          active: {bg: "#7aa2f7", fg: "#1a1b26", bold: true}
          hover: {underline: true}
```

![Three workspaces on a shared background, the active one highlighted in blue](/shots/style-items.png)

An item uses the colors, format, font, cursor and tooltip of the module unless `item` sets
its own. `padding` and `effects` of the module are only for the outer box.

Some things have a fixed place:

- The states of a workspace, such as `active` and `urgent`, go under `item.states`.
- `hover` and `pressed` work in both. Under the module they react to the whole module, and
  under `item.states` to the item below the pointer.
- A [data state](#data-states) that uses a placeholder, such as `windows > 0`, goes under
  `item.states`. On the module itself, a condition can only use `states`.
- Effects that belong to an item, such as `spring`, go under `item.effects`.
- Options and mouse bindings stay on the module.

In the theme, `item` goes under the module's name, for example `theme.modules.ws.item`.
[Workspaces and tray icons](/docs/arranging#workspaces-and-tray-icons) covers the space
between items.

## Neighbor colors

`@prev` and `@next` are the background colors of the module before and after. With them, a
separator can take its colors from both sides, which is how powerline arrows are made:

```yaml
bar:
  layout:
    separator: {format: "\ue0b2", fg: "@next", bg: "@prev"}
right:
  - battery: {bg: "#3b4261", padding: [0, 1]}
  - volume: {bg: "#565f89", padding: [0, 1]}
  - clock:
      format: "{time:%H:%M}"
      fg: "#1a1b26"
      bg: "#7aa2f7"
      padding: [0, 1]
```

![Three modules in different colors, with an arrow between them that joins the two colors](/shots/style-neighbor.png)

`\ue0b2` is the arrow from the Nerd Fonts symbols. It's written as an escape because most
editors can't show it, and it only works in double quotes.

They can be used for `fg` and `bg` of the bar's separator, a [`join`](/docs/arranging#join)
or a module, and in [inline styles](/docs/format-strings#inline-styles). The `separator` of
`ws` and `tray` doesn't take them, because it only sits between items of the same module.

- Empty space between modules is skipped, so a `gap` doesn't change the color.
- If the neighbor's background is `@prev` or `@next` too, its color comes from the module
  after that. Two modules whose backgrounds point at each other both have no background.
- Next to a group, it's the background of the group. If the group has no `padding`, it's
  the one of the module at that end of it.
- At the ends of the bar, it's `bar.bg`. If that isn't set, a separator there with
  `fg: "@next"` or `"@prev"` can't be seen, because pawbar has no color to give it.
