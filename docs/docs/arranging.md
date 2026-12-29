# Arranging modules

The bar has three parts, `left`, `middle` and `right`. Each one is a list of modules,
shown in the order they're written:

```yaml
left:
  - ws
  - window
middle:
  - clock: "{time:%H:%M}"
right:
  - volume
  - battery:
      format: "{icon} {percent}%"
      critical_at: 10
```

An entry in these lists has one of three forms:

| Entry | Meaning |
|---|---|
| `- volume` | the module with its [defaults](/docs/configuration#defaults) |
| `- clock: "{time:%H:%M}"` | the module with a different `format` and nothing else changed |
| `- battery: {critical_at: 10}` | the module with any of its options changed |

The same module can be used more than once, with different options each time.
[Modules](/docs/modules) lists all of them. There are also two entries that
aren't modules. [`join`](#join) changes the space at one place, and [`group`](#groups) puts
several modules together.

## Separators and gaps

By default, modules are placed directly next to each other. `gap` adds empty space
between them, and `separator` draws something there:

```yaml
bar:
  layout:
    gap: 1
    separator: "│"
right:
  - ram
  - disk
  - battery
  - clock: "{time:%H:%M}"
```

![Four modules with a line between each of them](/shots/separator.png)

| Key | Default | What it does |
|---|---|---|
| `gap` | `0` | space between two modules, as a [length](/docs/bar#lengths-and-boxes) such as `1` or `"6px"` |
| `separator` | none | text drawn between two modules |
| `gap_hit` | `1` | how much of the space between two modules reacts to the mouse, from `0` to `1` |

Under `bar.layout` they apply to the whole bar. A [group](#groups) can set them for
the modules inside it, and a [`join`](#join) for a single place.

With a separator, the gap is added on both sides of it, so the modules above are three
cells apart, with the line in the middle cell.

A module that currently shows nothing takes up no space, and the gap and separator
next to it disappear along with it.

### Separator style

A separator can also be a mapping. It takes `format`, `padding`, `fg`, `bg` and the text
attributes `bold`, `italic`, `underline`, `strikethrough`, `dim`, `blink` and `reverse`:

```yaml
bar:
  layout:
    separator: {format: "/", fg: "#565f89", padding: [0, 1]}
```

Its text is fixed and can't contain placeholders. For powerline separators, which take
their colors from the modules next to them, see
[Neighbor colors](/docs/styling#neighbor-colors).

### Mouse input in gaps

The space between two modules counts as part of them for hovering, clicking and
scrolling, so there's no dead spot between them. With a `gap_hit` of `1`, all of it is
split evenly, including the separator, and each module gets the half closer to it. With
`0.5`, each module gets a quarter, and the middle doesn't react to anything. `0` turns
this off.

### Overlapping modules

A negative `gap` moves each module over the one before it. The later module is drawn on
top and gets the clicks where they overlap.

## `join`

A `join` entry sets the space between two modules at one place, instead of what
`bar.layout` or the group says:

```yaml
bar:
  layout:
    gap: 1
right:
  - ram
  - disk
  - join: "│"
  - volume
  - battery
  - join: 4
  - clock: "{time:%H:%M}"
```

![A line between the disk and the volume, and a wider gap before the clock](/shots/join.png)

| Value | What it sets |
|---|---|
| `4` or `"6px"` | the gap |
| `"│"` | the separator |
| `{gap: 0, separator: "/"}` | any of `gap`, `separator` and `gap_hit` |

Anything it doesn't set stays the same, which is why the line above still has a gap of
one cell on both sides. `{gap: 0, separator: ""}` removes both. A number as a
separator has to be written as a mapping, `{separator: "2"}`, because it would be taken
as a gap otherwise.

At the start or end of a list, a `join` adds space between the modules and the edge of
the bar.

Unlike the normal separator, a `join` stays when the module next to it shows nothing.
With a `join: "│"` on both sides of such a module, two lines remain.

## Workspaces and tray icons

`ws` and `tray` contain several items, one for each workspace or icon. `gap`,
`separator` and `gap_hit` in their own options set the space between those:

```yaml
left:
  - ws:
      gap: 1
      separator: "·"
```

![Three workspaces with a dot between them](/shots/item-separator.png)

They aren't affected by the values from `bar.layout` or a group.
[Items](/docs/styling#items) covers the colors and the padding of a single
workspace or icon.

## Groups

A `group` puts several modules in one box with a shared background, tooltip, or mouse
binding:

```yaml
bar:
  layout:
    gap: 2
right:
  - group:
      bg: "#3b4261"
      padding: [0, 1]
      gap: 1
      modules: [ram, disk, battery]
  - clock: "{time:%H:%M}"
```

![Three modules on a shared background, next to a clock without one](/shots/group.png)

| Key | What it does |
|---|---|
| `modules` | the modules in the group, written the same way as in `left`, `middle` and `right`; required |
| `gap`, `separator`, `gap_hit` | the [space](#separators-and-gaps) between them |
| `padding` | space between them and the edge of the group |
| `fg`, `bg`, `bold`, ... | colors and text attributes |
| `font`, `text_size`, `valign`, `cursor` | the other [style keys](/docs/styling#style-keys) |
| `priority` | a whole number; modules with a lower one get [shorter](/docs/format-strings#compact-formats) first when the bar runs out of space |
| `effects` | [effects](/docs/effects) over the whole group |
| `tooltip` | a [tooltip](/docs/mouse#tooltips) for modules that don't have one |
| `on` | [mouse bindings](/docs/mouse) for the whole group |
| `drawer` | hides all but one of the modules, see [Drawers](#drawers) |

A group has no `format`, `maps` or `states`.

The modules inside take over the style keys and `priority`, and can still set their
own. Spacing keys that the group leaves out come from the group around it, or from
`bar.layout`.

A click goes to the module first. The group's binding only runs if the module has none
for that button. Group bindings can run commands and send notifications, but they can't
open menus or use a module's own actions.

Groups can contain other groups. A group in which no module shows anything
disappears, including its background and padding.

### Tip: Floating segments {#floating-segments}

A transparent bar with one group on each side and one in the middle looks like three seperate
bars. Here, the groups get a rounded background from the [`pill`](/docs/effects#pill) effect:

```yaml
bar:
  bg: transparent
  shaders: true
  layout: {height: 36px, margin: [8px, 12px, 0]}
theme:
  vars: {segment: "#24283b"}
left:
  - group:
      effects: {pill: {fill: "@segment", radius: 12}}
      padding: [0, 1]
      modules: [ws]
middle:
  - group:
      effects: {pill: {fill: "@segment", radius: 12}}
      padding: [0, 2]
      modules: [mpris]
right:
  - group:
      effects: {pill: {fill: "@segment", radius: 12}}
      padding: [0, 2]
      gap: 2
      modules: [volume, battery, clock]
```

![The same bar twice, in three segments with the desktop visible between them. The first one has rounded corners, the second one square corners](/shots/segments.png)

The second bar in the picture has `bg: "@segment"` on the groups instead of `effects`, which works
without `shaders`. A `bg` is only as high as the text, while a `pill` is as high as the bar. The
color also has to be different from the `background` in `kitty.conf`, because kitty makes that
color transparent too.

## Drawers

With `drawer`, a group only shows one of its modules. The others appear when the pointer
is over it:

```yaml
right:
  - group:
      drawer: {leader: last}
      bg: "#3b4261"
      padding: [0, 1]
      modules: [locale, disk, ram]
  - clock: "{time:%H:%M}"
```

![The pointer moves onto the memory usage, the locale and the disk usage appear next to it, and disappear after the pointer leaves](/shots/drawer.webp)

| Key | Default | What it does |
|---|---|---|
| `reveal` | `hover` | what opens it: `hover` or `click` |
| `leader` | `first` | the module that's always visible: `first` or `last` |
| `hide_delay` | `400ms` | how long it stays open after the pointer leaves; only with `hover` |

`drawer: hover` and `drawer: click` are short for a mapping with only `reveal`, and
`drawer: true` uses the defaults for all three.

On the right part of the bar, `leader: last` keeps the visible module in place when the
drawer opens. With `first`, it moves to the left to make room for the others.

A drawer with `click` opens on a left click on the visible module, and stays open until
the next one. The module's own left click still works, so with `volume` as the visible
module, the same click also mutes the sound. A module without a left click binding, or
with [the binding removed](/docs/configuration#defaults), avoids that.

The `toggle-drawer` action opens and closes the drawer from another button:

```yaml
right:
  - group:
      drawer: click
      on:
        right: toggle-drawer
      modules: [volume, backlight]
```
