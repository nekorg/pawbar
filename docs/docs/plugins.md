# Plugins

A plugin adds a module to pawbar. It's a folder with a program, in any programming language, and the
file `plugin.yaml`, which describes the module. The program sends the values to display, and pawbar
draws them. The format, colors, states, mouse bindings and menus of a plugin are configured the same
way as for a [built-in module](/docs/modules).

This recording shows the plugin `pomodoro`, a timer. A left click starts it, and a right click opens
its menu:

![A click starts a 50 minute timer, which turns red and counts down. A menu below it switches to 25 minutes](/shots/plugin-pomodoro.webp)

[Writing a plugin](/docs/writing-a-plugin) explains how to make one, with the code of this timer.

::: warning
Plugins don't run in a sandbox. A plugin has the same permissions as any other program you start, so
it can read your files, including `~/.ssh`, and use the network. A plugin that crashes doesn't affect
the bar, but there is no protection against a malicious one. Read the code before you install it.
:::

## Installing

`plugin add` downloads a plugin with `git`:

```sh
pawbar plugin add author/project
pawbar plugin add author/project@v1.2
pawbar plugin add https://example.com/project.git
```

`author/project` is a repository on GitHub. Any other source has to be a URL that git can clone. The
version depends on what comes after the source:

| Source | Installed version |
|---|---|
| nothing after it, on GitHub | the latest release. Without a release, the default branch |
| nothing after it, on other hosts | the highest version tag. Without a tag, the default branch |
| `@` and a tag, such as `@v1.2` | this version. `plugin update` doesn't change it |
| `@` and a full commit hash | this commit. `plugin update` doesn't change it |

If the program has to be compiled and isn't in the repository, `plugin add` downloads the binary for
your architecture from the release on GitHub, and prints that it did. There is no central list of
plugins, and nobody reviews them. It's a stranger's git repository.

Nothing from the plugin is run during the installation. It starts when the config has an entry with its
name:

```yaml
right:
  - pomodoro:
      work: 50m
      states:
        running: {fg: "@urgent"}
  - clock
```

## Updating and removing

| Command | What it does |
|---|---|
| [`pawbar plugin list`](/docs/cli#plugin-list) | lists the plugins with their version and source, and the reason if one can't run |
| [`pawbar plugin update`](/docs/cli#plugin-update) | installs the newest version of all plugins, or only of the ones named after it |
| [`pawbar plugin remove NAME`](/docs/cli#plugin-remove) | deletes a plugin |

Plugins are never updated automaticaly. A running bar uses the new version the next time the config is
saved.

To change a plugin that was installed with `@`, run `plugin add` again with a different version. Without
a version, it installs the newest one, and later updates include the plugin again.

If you edited files of a plugin, `update` prints an error and leaves the plugin as it is. `remove` lists
the edited files and asks before it deletes them. To edit a plugin permanently, put a copy of it into
your [own folder](#where-they-live).

## Options

`pawbar config defaults` prints the defaults of a plugin, the same as for a built-in module:

```sh
pawbar config defaults pomodoro
```

```yaml
format: "󰔟 {left}"
work: 25m
states: { running: { fg: "@active" } }
on: { left: toggle, right: menu }
```

All options, placeholders, states and actions of a plugin are listed in its `plugin.yaml`, with a
description. The actions are called `verbs` there. [Style keys](/docs/styling#style-keys),
[`states`](/docs/styling#states) and [`on`](/docs/mouse#on-bindings) work with every plugin.

`pawbar config check` also checks the entries of plugins. It reports misspelled options and
placeholders, and programs that a plugin requires but that aren't installed:

```
pawbar.yaml:2:16: right[0].pomodoro: unknown key "wrok" (did you mean "work"?)
```

When an option is changed in the config, the program of the plugin is restarted. Options with
`live: true` in `plugin.yaml` are applied without a restart. Only these options can also be set in a
state. In this example, the plugin `traffic` has a live option `tick`, which is shorter while the
pointer is over the module:

```yaml
right:
  - traffic:
      tick: 10s
      states:
        hover: {tick: 1s}
```

## Plugin folders {#where-they-live}

A plugin can also be installed by copying its folder. These locations are searched, and if two plugins
have the same name, the first one is used:

| Folder | Content |
|---|---|
| `plugins/` next to `pawbar.yaml` | your own plugins, and ones you copied there |
| `~/.local/share/pawbar/plugins/`, or `$XDG_DATA_HOME/pawbar/plugins/` | plugins installed with `plugin add` |
| `pawbar/plugins/` in each folder of `$XDG_DATA_DIRS`, for example `/usr/share/pawbar/plugins/` | plugins from packages of the distribution |

`plugin list` shows the plugins of all folders. `update` and `remove` only work with the ones that were
installed with `plugin add`. A plugin can't have the name of a built-in module.

## Processes {#running}

Each entry in the config is a separate process, which is shared by the bars of all monitors. Two entries
with the same plugin are two processes. If a section under [`outputs`](/docs/bar#per-output-overrides)
changes the entry for a monitor, that monitor has its own process.

If the program exits, the bar shows [`⚠` and the name](/docs/faq#error-chip) of the plugin, and the
program is started again after 1 second. The delay doubles each time, up to 30 seconds, and is back at
1 second once the program has run for 30 seconds. The error output of the program is in the
[log](/docs/faq#log), and its last lines usually contain the reason.

Some plugins draw their own menus in a kitty panel. While such a menu is open, pawbar sends the plugin a
message every second. If there is no answer for 3 seconds, or the kitty panel of the menu no longer
responds, the program is stopped. This closes the menu, and the program is started again. The bar isn't
affected.
