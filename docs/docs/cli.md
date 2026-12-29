# Command line

`pawbar` without a command starts the bar. The other commands check the config, show the
defaults of modules, manage plugins and compile effects.

`--help` after any command prints its flags.

## Global flags

These flags work with every command:

| Flag and variable | What it does |
|---|---|
| `--config=PATH`<br>`PAWBAR_CONFIG` | the config file to use, by default `~/.config/pawbar/pawbar.yaml` |
| `--log-level=LEVEL`<br>`PAWBAR_LOG_LEVEL` | how much is logged: `trace`, `debug`, `info` (default), `warn` or `error` |
| `--kitty-cmd=PATH`<br>`PAWBAR_KITTY_CMD` | the kitty binary to use, instead of `bar.kitty.command` |
| `--kitty-persist=MODE`<br>`PAWBAR_KITTY_PERSIST` | turns [persist support](/docs/effects#persist-support) `on` or `off`. The default, `auto`, depends on the version of kitty |
| `--version` | prints the version of pawbar and exits |
| `-h`, `--help` | prints the help and exits |

`--kitty-cmd` and `--kitty-persist` aren't listed in `--help`.

The variable is used when the flag isn't give. This starts the bar with another config, once
with the flag and once with the variable:

```sh
pawbar --config=test.yaml
PAWBAR_CONFIG=test.yaml pawbar
```

## `run`

Starts a bar on every monitor selected by [`bar.outputs`](/docs/bar#monitors). The flags of
`run` also work without the command, so `pawbar --strict` is the same as `pawbar run --strict`.

| Flag and variable | What it does |
|---|---|
| `--strict`<br>`PAWBAR_STRICT=true` | doesn't start if the config has [errors](/docs/configuration#errors), same as `bar.strict` |
| `--output=NAME`<br>`PAWBAR_OUTPUT` | shows the bar on this monitor and ignores `bar.outputs` |
| `--exit-without-monitors`<br>`PAWBAR_EXIT_WITHOUT_MONITORS=true` | exits when no monitor is left, same as `bar.exit_without_monitors` |

`--output` accepts several monitors, separated by commas or with the flag repeated. `all`
selects every monitor. With `none`, pawbar exits right away.

```sh
pawbar --output=DP-1,HDMI-A-1
```

Only one pawbar can run in a desktop session, since it already covers every monitor. A second
one prints the process ID of the first and exits.

The log is printed to the terminal and written to `~/.local/state/pawbar/pawbar.log`. When
the file is larger than 1 MiB at startup, it's renamed to `pawbar.log.old` and a new one is
started.

## `config check`

Prints every error in the config with its line and column, without starting the bar. The
[`outputs`](/docs/bar#per-output-overrides) sections of all monitors are checked too, including
monitors that aren't connected.

```
pawbar.yaml:5:5: middle[0].clok: unknown module "clok" (did you mean "clock"?)
```

It exits with 1 if there are errors, and with 0 otherwise.

It also reports problems with installed plugins, and when effects are on but `slangc` is
missing or kitty is too old. These depend on the system and not on the config, so they don't
change the exit status.

## `config resolved`

Prints the options, style, `priority` and `on` bindings of every module, after the defaults, the
`theme` and the entry are [merged](/docs/configuration#merge-order). This shows which value a
module uses when a key is set in several places. Styles from `states` aren't included.

For a config with only `- clock: {fg: "#7aa2f7"}` on the left, it prints:

```yaml
# left[0] clock
auto_tick: true
fg: "#7aa2f7"
format: "{time:%Y-%m-%d %H:%M:%S}"
"on":
  right: calendar
tick: 5s
```

`--output=NAME` prints the bar of that monitor, with its
[`outputs`](/docs/bar#per-output-overrides) section applied. Without it, the sections in
`outputs` are ignored.

## `config defaults`

Without a name, it lists every module with a short description, including installed plugins.
With one or more names, it prints the defaults of these modules as YAML, which can be copied
into the config:

```sh
pawbar config defaults
pawbar config defaults ws clock
```

## `plugin add`

Installs a plugin into `~/.local/share/pawbar/plugins`. It needs `git`, and doesn't run
anything from the plugin. The source is `author/project` for a repository on GitHub, or any
URL that git can clone:

```sh
pawbar plugin add author/project
pawbar plugin add author/project@v1.2
pawbar plugin add https://example.com/project.git
```

A tag or a full commit hash after `@` installs that version, and `plugin update` doesn't change
it. Without a version, it installs the newest release on GitHub, or the newest version tag from
other hosts. If there is none, it installs the default branch.

The plugin is used once the config has an entry with its name. See
[Plugins](/docs/plugins#installing) for the details.

## `plugin list`

Lists every plugin with its version and where it came from. `(fixed)` marks plugins that were
installed with a version after `@`. Below the list, it reports plugins that can't run, for
example because a program they need is missing, and plugins that aren't used because
[another folder](/docs/plugins#where-they-live) has one with the same name.

## `plugin update`

Updates the named plugins to their newest version, or all of them without a name:

```sh
pawbar plugin update
pawbar plugin update pomodoro
```

A plugin with edited files isn't updated, since that would undo the edits. A running bar uses
the new version the next time the config is saved.

## `plugin remove`

Deletes a plugin that was installed with `plugin add`:

```sh
pawbar plugin remove pomodoro
```

If files in its folder were edited or added, it lists them and asks before deleting them.
Plugins that were copied into a folder by hand have to be deleted by hand.

## `plugin run`

Runs the plugin in a folder in the terminal, without a bar. It prints every message between
pawbar and the plugin, and accepts typed commands to test the plugin's verbs and mouse events.
See [Testing](/docs/plugin-testing).

```sh
pawbar plugin run ./pomodoro -o work=10s
```

`-o NAME=VALUE`, or `--option`, sets an option of the plugin like in the config, and can be
repeated. The command exits with 1 if the plugin sent an invalid message or its config has
an error.

## `shaders warmup`

Compiles the [effects](/docs/effects#compiling-and-restarts) used in the config and fills
kitty's shader cache, so the next start of the bar is faster. This is useful after an update of
pawbar or kitty, or after changing a `.slang` file.

| Flag | What it does |
|---|---|
| `--all` | also compiles the built-in effects and your own effects that aren't in the config |
| `--no-kitty` | doesn't fill kitty's shader cache, same as `prewarm_kitty: false` in the config |

## `version`

Prints the version of pawbar and of the kitty it uses, and which features work with this
kitty:

```
pawbar v0.2.1 (f9e999a, 2026-12-25)
kitty 0.51.1 (kitty)
  bar and menus      yes
  shader effects     yes
  stateful effects   no, needs a kitty newer than 0.51.1
  detailed mouse     no, needs kitty 1.0
```

Stateful effects are `ripple`, `fade` and `spring`, which need
[persist support](/docs/effects#persist-support). The requirements of each feature are listed
in [Compatibility](/docs/compatibility). `pawbar --version` only prints the first line.

## Environment variables

The variables of the flags are listed with the flags above. pawbar also reads these:

| Variable | What it sets |
|---|---|
| `SLANGC` | the `slangc` command used to compile effects, can include arguments |
| `KITTY_CONFIG_DIRECTORY` | the folder with `kitty.conf`, same as for kitty itself |
| `XDG_CONFIG_HOME` | used instead of `~/.config`, for `pawbar/pawbar.yaml` and `kitty/kitty.conf`. If it has no `pawbar.yaml`, the one in `~/.config` is used |
| `XDG_CACHE_HOME` | used instead of `~/.cache`, for compiled effects |
| `XDG_STATE_HOME` | used instead of `~/.local/state`, for the log |
| `XDG_DATA_HOME` | used instead of `~/.local/share`, for installed plugins |
| `XDG_DATA_DIRS` | more folders with [plugins](/docs/plugins#where-they-live), usually from packages |

## Exit status

| Status | Meaning |
|---|---|
| `0` | the command succeeded |
| `1` | the command failed, `config check` found errors, or `plugin run` found an error in the plugin |
| `2` | the command line is wrong, for example an unknown flag |
