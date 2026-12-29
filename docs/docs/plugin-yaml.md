# `plugin.yaml`

This file describes a [plugin](/docs/writing-a-plugin). It has to be at the top of the plugin's folder.
`name`, `command` and `protocol` are required.

| Key | Content |
|---|---|
| `name` | name of the module in the config. Lowercase letters, digits and `_`, starting with a letter. It can't be the name of a built-in module |
| `doc` | description of the module in one line |
| `command` | the program and its arguments, as text or as a list. A path with `/` is relative to the folder of the plugin, and any other name is searched in `PATH` |
| `protocol` | version of the protocol, currently `1` |
| `version`, `homepage` | information for readers of the file. `plugin add` uses the git tags for the version |
| `requires` | list of programs the plugin requires. The plugin isn't started if one is missing |
| `options` | [options](#options) |
| `placeholders` | [placeholders](#placeholders) |
| `open_placeholders` | `true` if the plugin also sends placeholders that aren't declared. Misspelled placeholders in a format are then not reported |
| `states` | states with a description, for example `running: the timer is counting down`. `hover` and `pressed` already exist and can't be declared |
| `verbs` | verbs with a description, for example `toggle: start or pause the timer`, or [a mapping](#verbs) |
| `items` | `true` if the module is a list of [items](/docs/writing-a-plugin#items) |
| `events` | list with `hover` and `mouse`, to call the functions [`hover`](/docs/sdk-python#bar-hover) and [`mouse`](/docs/sdk-python#bar-mouse) |
| `effects` | list of [effects](/docs/writing-a-plugin#effects) the program sets parameters for |
| `defaults` | [default configuration](#defaults) |

An unknown key is reported in the log and by [`plugin run`](/docs/plugin-testing).

## Options

Each option has a `type`, and can have a description in `doc`. The type `choice` also has a list of `values`:

```yaml
options:
  city: { type: string, doc: city for the forecast }
  unit: { type: choice, values: [celsius, fahrenheit] }
  tick: { type: duration, live: true, doc: update interval }
defaults:
  unit: celsius
  tick: 10m
```

An option without a value in `defaults` has to be set in the config, otherwise it's reported as an error. In
this example, that's `city`.

| Type | Value in the config | Value in the program |
|---|---|---|
| `string` | text | text |
| `int` | whole number | number |
| `number` | number | number |
| `bool` | `true` or `false` | bool |
| `duration` | text with a unit, such as `200ms` or `1m30s` | number of seconds. `Duration` in Go converts it |
| `percent` | whole number from 0 to 100, without `%` | number |
| `color` | any [color](/docs/styling#colors) | text in the form `#rrggbb`, also for names and colors of the kitty palette |
| `list` | list of texts | list of texts |
| `choice` | one of the texts in `values` | text |

When an option is changed in the config, the plugin is restarted. With `live: true`, the new
value is sent to the running program instead, and `options_changed` is called. Live options can also be set in
[states](/docs/plugins#options).

## Placeholders

A placeholder has a description, or a mapping with a `type` and the description in `doc`:

```yaml
placeholders:
  city: name of the city
  temp: { type: number, doc: temperature }
  updated: { type: time, doc: time of the last update }
```

The types are `text`, `number`, `bool` and `time`. With a type, a value of the wrong type is reported in the
log. `time` is required for a time, which can then be formatted like in [`clock`](/docs/modules/clock), for
example `{updated:%H:%M}`. Its value is the Unix time in seconds. The SDKs also accept a `datetime` in Python
and a `time.Time` in Go.

## Verbs

A verb has a description, or a mapping with these keys:

| Key | Content |
|---|---|
| `doc` | the description |
| `menu` | `true` if the verb opens a [menu](/docs/plugin-menus) |
| `smooth` | `true` to receive fractions of a scroll step in `steps`, for example for a volume. Without it, the verb is run once for each full step |

## Defaults

`defaults` has the same syntax as an entry in `pawbar.yaml`. It sets the default format, style, states,
bindings and options:

```yaml
defaults:
  format: "󰔟 {left}"
  work: 25m
  states: { running: { fg: "@active" } }
  on: { left: toggle, right: menu }
```

[Color names](/docs/styling#colors) such as `@active` and `@urgent` match the theme of the config.
