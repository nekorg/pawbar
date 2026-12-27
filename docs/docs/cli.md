---
prev:
  text: 'Plugins'
  link: '/docs/plugins'
next:
  text: 'FAQ'
  link: '/docs/faq'
---
# CLI

Most of the time you type `pawbar` and never think about this page again.
The rest is for checking configs, debugging the cascade, and taking
screenshots of a bar that runs in a terminal that runs on your wallpaper.

```
pawbar [global flags] <command> [flags]
```

A bare `pawbar` is `pawbar run`, and `run`'s flags work without naming it:
`pawbar --strict` is `pawbar run --strict`. Every flag with an environment
variable reads it when the flag is not given.

## Commands

| command | does |
|---|---|
| [`run`](#run) | run the bar on every selected monitor (the default) |
| [`config check`](#config-check) | validate the config and exit |
| [`config resolved`](#config-resolved) | print the fully merged configuration |
| [`config defaults`](#config-defaults) | list modules, or print their shipped defaults |
| [`plugin add`](#plugin) | install a plugin |
| [`plugin list`](#plugin) | list plugins and where they came from |
| [`plugin update`](#plugin) | move plugins to their newest version |
| [`plugin remove`](#plugin) | delete a plugin |
| [`plugin run`](#plugin-run) | run a plugin in the terminal, without a bar |
| [`shaders warmup`](#shaders-warmup) | compile effects ahead of a start |
| [`dev preview`](#dev-preview) | render the bar in a headless sway and save a PNG |
| [`dev screenshot`](#dev-screenshot) | capture the running bar |

`pawbar <command> --help` prints a command's flags.

## Global flags

| flag | env | default | meaning |
|---|---|---|---|
| `--config=PATH` | `PAWBAR_CONFIG` | `$XDG_CONFIG_HOME/pawbar/pawbar.yaml` | config file |
| `--log-level=LEVEL` | `PAWBAR_LOG_LEVEL` | `info` | `trace`, `debug`, `info`, `warn` or `error` |
| `-h`, `--help` | | | help for the command |

## `run`

Starts the bar on every monitor `bar.outputs` selects, and keeps running
until killed. A second instance in the same session refuses to start.

| flag | env | meaning |
|---|---|---|
| `--strict` | `PAWBAR_STRICT` | refuse to start on any config issue, same as `bar.strict` |
| `--output=NAME,...` | `PAWBAR_OUTPUT` | monitors to put a bar on, overriding `bar.outputs`; repeatable, or `all` / `none` |
| `--exit-without-monitors` | `PAWBAR_EXIT_WITHOUT_MONITORS` | exit instead of waiting when the compositor reports no monitors |

## `config check`

Loads the config the way `run` would, prints every issue with its position,
and exits `1` if there were any. Shader requirements (`slangc`, kitty
version) are checked too when `bar.shaders` is on. Nothing is started.

```sh
pawbar config check && echo fine
```

## `config resolved`

Prints what every slot ends up with after the cascade (shipped defaults,
`theme.defaults`, the entry) with no state active: options, block keys,
`priority` and `on:` bindings. Issues go to stderr. This is what to read
when a key is not doing what you think.

| flag | meaning |
|---|---|
| `--output=NAME` | that monitor's bar, with its `outputs:` section applied; default is the shared config |

## `config defaults`

```sh
pawbar config defaults              # list every module
pawbar config defaults ws clock     # print their shipped defaults
```

[Plugins](/docs/plugins) count as modules here.

The output is the embedded yaml verbatim, so it pastes straight into a
config.

## `plugin`

```sh
pawbar plugin add SOURCE
pawbar plugin list
pawbar plugin update [NAME...]
pawbar plugin remove NAME
```

`SOURCE` is `author/project` on GitHub or any URL git can clone, and
`@VERSION` at the end keeps it on that tag or commit. None of these start a
plugin. The details are in [Plugins](/docs/plugins#installing).

## `plugin run`

```sh
pawbar plugin run DIR [-o NAME=VALUE]...
```

Runs the plugin in `DIR` in your terminal and shows what is said both ways. It
is for writing one; see [Trying it](/docs/writing-a-plugin#trying-it).

| flag | meaning |
|---|---|
| `-o`, `--option=NAME=VALUE` | set an option, as in the config; repeatable |

## `shaders warmup`

Compiles the effects the config uses and warms kitty's shader cache, so the
next start does not wait on `slangc`. Run it after an upgrade or after
editing a `.slang` file.

| flag | meaning |
|---|---|
| `--all` | also precompile unused built-in and user effects |
| `--no-kitty` | skip warming kitty's own shader cache |

## `dev preview`

Starts a headless sway, runs the bar in it, and saves a PNG. Needs `sway`,
`swaymsg` and `grim`. Nothing touches your session.

| flag | default | meaning |
|---|---|---|
| `--out=PATH` | | output PNG |
| `--fixture=PATH` | | fixture yaml with fake module data, or `default` |
| `--resolution=WxH` | `1920x1080` | virtual output size |
| `--scale=N` | `1` | virtual output scale |
| `--wallpaper=VALUE` | `#1a1f2b` | background hex or image path |
| `--hover=TARGET` | | hover a module, a `module:region`, or a group `id` |
| `--press=TARGET` | | press one |
| `--click=TARGET` | | press and release one |
| `--wait=MS` | | wait after hover, press or click before capturing |
| `--height=INT` | `0` | crop height in logical pixels; `0` is bar height plus margin |
| `--full` | | capture the whole output instead of cropping to the bar |
| `--software` | | force software GL (llvmpipe) |
| `--batch=PATH` | | yaml manifest of shots to take in one session |
| `--sheet=PATH` | | stack the batch into one contact sheet PNG |

## `dev screenshot`

Captures the bar that is already running, through kitty.

| flag | meaning |
|---|---|
| `--out=PATH` | output PNG; empty writes it to stdout |
| `--output=NAME` | the monitor whose bar to capture |
| `--socket=PATH` | kitty control socket; default is the running bar's |
| `--match=EXPR` | an explicit kitty `--match` expression |

## Environment

Besides the flag twins above:

| variable | meaning |
|---|---|
| `PAWBAR_KITTY_PERSIST` | `auto`, `on` or `off`: force kitty persist texture support, for kitty builds whose version lies; see [Persist support](/docs/effects#persist-support) |
| `PAWBAR_KITTY_CMD` | the kitty binary, overriding `bar.kitty.command` |
| `SLANGC` | the `slangc` to run, split like a shell would |
| `XDG_CONFIG_HOME` | where the default config lives; unset means `~/.config` |
| `KITTY_CONFIG_DIRECTORY` | where `kitty.config: inherit` looks for `kitty.conf`, as kitty does |
| `XDG_CACHE_HOME` | where compiled effects are cached |
| `XDG_DATA_HOME`, `XDG_DATA_DIRS` | [where plugins live](/docs/plugins#where-they-live) |

`PAWBAR_KITTY_PERSIST` and `PAWBAR_KITTY_CMD` also exist as the flags
`--kitty-persist` and `--kitty-cmd`. They are hidden from `--help` because
they are for testing kitty builds, not for daily use.

## Exit status

| code | meaning |
|---|---|
| `0` | success |
| `1` | `config check` found issues, `--strict` refused a config, `plugin run` saw a mistake, or the command failed |
| `2` | bad command line |
