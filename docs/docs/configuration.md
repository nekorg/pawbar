# Configuration

pawbar is configured with a YAML file at `~/.config/pawbar/pawbar.yaml`. If
`XDG_CONFIG_HOME` is set, it's looked up there first, then in `~/.config`. If
neither has one, pawbar writes the
[example config](https://github.com/nekorg/pawbar/blob/main/docs/examples/pawbar.yaml)
there when the bar starts, to `XDG_CONFIG_HOME` if that is set.

The `--config` flag and the `PAWBAR_CONFIG` environment variable both take a path to
a different file. That file is never created.

## Sections

The file has six top-level sections, and all of them are optional.

| Section | What it configures | Page |
|---|---|---|
| `bar` | the edge, size and spacing of the bar, and which monitors have one | [Bar and monitors](/docs/bar) |
| `theme` | named colors, and styles that apply to every module or to every menu | [Styling](/docs/styling) |
| `left`, `middle`, `right` | the modules on each part of the bar, in order | [Arranging modules](/docs/arranging) |
| `outputs` | changes to any of the above for a single monitor | [Per-output overrides](/docs/bar#per-output-overrides) |

Some parts of `bar` are on other pages. `bar.menus` and `bar.scroll` are in
[Mouse, menus and tooltips](/docs/mouse), `bar.shaders` is in
[Effects](/docs/effects#enabling), and `bar.kitty` and `bar.text` are in
[How it works](/docs/how-it-works).

[All options](/docs/options) lists every key in one place.

## Module entries

`left`, `middle` and `right` are lists of modules. A module can be written in
three ways:

```yaml
right:
  - volume
  - clock: "{time:%H:%M}"
  - battery:
      format: "{percent}%"
      fg: "#c8f542"
```

- `volume` is only a name, so it uses the module's defaults for everything.
- `clock` has a string after its name. That sets its `format`, the text the
  module shows, and leaves the rest at the defaults.
- `battery` has a mapping, which can set any of the module's keys. Keys that are
  left out stay at their defaults.

These keys work on every module:

| Key | What it does | Page |
|---|---|---|
| `format` | the text to show, with placeholders for the module's values | [Format strings](/docs/format-strings) |
| `fg`, `bg`, `bold`, `padding`, `font`, ... | colors, text attributes and spacing | [Styling](/docs/styling#style-keys) |
| `maps` | lookup tables for the format | [Lookup tables](/docs/format-strings#lookup-tables) |
| `states` | changes to any of these while a condition holds, such as hovering or a muted volume | [States](/docs/styling#states) |
| `on` | what clicks, scrolling and hovering do | [Bindings](/docs/mouse#on-bindings) |
| `tooltip` | a panel that opens when the pointer rests on the module | [Tooltips](/docs/mouse#tooltips) |
| `effects` | shader effects | [Effects](/docs/effects) |
| `priority` | a whole number, `0` by default; modules with a lower one shorten first when the bar runs out of space | [Compact formats](/docs/format-strings#compact-formats) |
| `id` | a unique name that keeps track of the entry when it's moved | [Hot reload](#hot-reload) |
| `defaults` | `false` starts the entry without the module's defaults | [Defaults](#defaults) |

`ws` and `tray` also take `item`, `gap`, `separator` and `gap_hit`, for the
[workspaces and icons](/docs/arranging#workspaces-and-tray-icons) inside them.

Most modules also have options of their own, like `tick` on the clock. Those are
listed with each module in [Modules](/docs/modules), along with its placeholders,
states and actions.

## Values

Some kinds of values are used in many places:

| Kind | Examples | |
|---|---|---|
| duration | `200ms`, `1.5s`, `1m30s` | a number with a unit: `ms`, `s`, `m` or `h`; only `0` can be written without one |
| length | `2`, `"6px"` | cells or pixels, see [Lengths and boxes](/docs/bar#lengths-and-boxes) |
| box | `[0, 1]`, `{x: 1}` | a length for each side, see [Lengths and boxes](/docs/bar#lengths-and-boxes) |
| color | `"#7aa2f7"`, `orange`, `"@accent"` | see [Colors](/docs/styling#colors) |

`fullscreen_reveal`, `shaders` and `overflow.ellipsis` under `bar`, and the `drawer` of
a group, can be turned on and off as a whole. They take `true`, `false`, or a mapping
with their settings, which also turns them on. `enabled: false` in the mapping turns
them off and keeps the settings in the file:

```yaml
bar:
  fullscreen_reveal:
    enabled: false
    delay: 100ms
```

## Defaults

Every module has defaults for its format and its options, and usually also for
some colors and mouse bindings. They are written in the same syntax as the
config, and can be printed with:

```sh
pawbar config defaults volume
```

Setting a key in an entry replaces the default for that key. To remove a default
without replacing it, set it to `~`. This removes the click binding and the
highlight of the active workspace:

```yaml
left:
  - ws:
      on:
        left: ~
      item:
        states:
          active: ~
```

This also works for a single [style key](/docs/styling#style-keys), and removes what the
[theme](/docs/styling#theme) sets for it too. In a state, the key then has the same value as
without the state. This removes the background of the active workspace, and changes its text
color:

```yaml
left:
  - ws:
      item:
        states:
          active: {bg: ~, fg: "@active"}
```

An option of a module always needs a value, so `~` keeps its default.

`defaults: false` drops all the defaults of an entry. The entry then has to set
`format` and every option the module has, and `pawbar config check` lists the ones
that are missing:

```yaml
right:
  - clock:
      defaults: false
      format: "{time:%H:%M}"
      tick: 1m
      auto_tick: true
```

`bar.defaults: false` does this for every module on the bar.

## Merge order

The same key can be set in several places, for example `fg` in the theme, on a
group and on the module itself. They are applied in this order, and a later one
overrides an earlier one:

1. the module's [defaults](#defaults)
2. `theme.defaults`, which applies to every module
3. `theme.modules.<name>`, which applies to every module with that name
4. the [groups](/docs/arranging#groups) the module is in, from the
   outermost to the innermost
5. the module's own entry
6. the [states](/docs/styling#states) that are active

Each key is merged on its own, so an entry that sets only `fg` still takes its `bg`
from the theme.

When several states are active, they are also applied in a fixed order. The
module's own states come first, then [data states](/docs/styling#data-states), user
states, `hover`, and `pressed` last. A state can be styled in the defaults, in
both theme sections and in the entry, and these are merged in the order above.

`pawbar config resolved` prints every module with all of this already merged,
which shows where a value ended up. With `--output HDMI-A-1` it does the same for
the bar on that monitor.

## Errors

`pawbar config check` reads the config and prints every error in it without starting the
bar, with the line and column, and a suggestion if there's a close match:

```
pawbar.yaml:5:5: middle[0].clok: unknown module "clok" (did you mean "clock"?)
```

It exits with 1 if there are errors, so it can be used in scripts. The same errors
are in pawbar's log when it starts or reloads.

An error in a module's entry only affects that module. The bar shows its name with
a warning sign in its place, and the other modules work as usual:

![A bar with a red warning sign and the name clok in the middle](/shots/error-chip.png)

With `bar.strict: true`, or `pawbar run --strict`, pawbar doesn't start if the
config has any error. If an error is introduced while it's running, it keeps the
config it already has.

## Hot reload

pawbar watches the config and applies changes when the file is saved. Modules
whose entry didn't change keep running. Those that did are updated in place, or
restarted if the module can't be updated.

![A config is edited below the bar. The clock changes after saving, a misspelled module appears in red, and works after it is corrected](/shots/hot-reload.webp)

If the new file isn't valid YAML, it's ignored, and the bar keeps the previous
config until the file is fixed.

`kitty.conf` is watched too, since the bar takes its font and colors from it.

Some settings are only read when pawbar starts, so changing them needs a restart:

- `bar.kitty`
- `bar.font`
- `bar.shaders`, except for `pause_animations`
- `bar.menus.target` and `bar.menus.max`
- `bar.exit_without_monitors`

On a reload, modules are matched to their previous entry by position. Adding,
removing or reordering entries shifts the ones after them, so those are
restarted. For most modules that makes no difference, but `awake`, for
example, is off again after a restart. An entry with an `id` is matched by its
`id` instead, and keeps running when it moves, even to another side of the bar:

```yaml
right:
  - awake:
      id: keep
```

With `--config`, hot reload needs the config's directory to exist when pawbar starts.
If it's created later, pawbar has to be restarted once.

## Reusing parts

YAML's own anchors and merge keys can be used to share settings between entries.
`&pill` names a mapping, `*pill` inserts it, and `<<: *pill` merges it with other
keys:

```yaml
right:
  - cpu: &pill
      bg: "#24283b"
      padding: [0, 1]
  - ram:
      <<: *pill
      bold: true
  - disk: *pill
```

The anchor has to be on an actual entry, because an unknown top-level key made only
to hold it is an error. To share a color, use a
[theme variable](/docs/styling#theme) instead.

There is no other templating, and I'd like to keep it that way.
