---
prev:
  text: 'Effects'
  link: '/docs/effects'
next:
  text: 'CLI'
  link: '/docs/cli'
---
# Plugins

A plugin is a module somebody else wrote, in whatever language they felt
like. It is a folder with a `plugin.yaml` and a program. pawbar starts the
program, the program says what there is to show, and pawbar does the
formatting, colors, states, bindings and menus as it does for its own.

**What it is:** one module per plugin, configured, restyled and typo-checked
exactly like a built-in one. **What it is not:** a sandbox. A plugin runs as
you, with your files, your network and your `~/.ssh`. pawbar guards against
bad code, not bad people. Read what you install.

To write one, see [Writing a plugin](/docs/writing-a-plugin).

## Installing

```sh
pawbar plugin add author/project        # GitHub
pawbar plugin add author/project@v1.2   # that version, and it stays there
pawbar plugin add https://host/x.git    # anything git can clone
```

Then name it in the config like any other module, and save:

```yaml
right:
  - pomodoro:
      work: 50m
      states:
        running: { fg: "@urgent" }
  - battery
```

`plugin add` needs `git`. It takes the newest release, or the default branch
of a repo that never had one, and tells you what it put where. A plugin that
has to be compiled comes as a prebuilt binary from the project's GitHub
release, and pawbar says so when it downloads one. There is no registry, no
review and no star rating. There is a stranger's git repo.

Installing runs nothing. Nothing starts until your config names it, and
nothing updates until you say so.

| command | does |
|---|---|
| `pawbar plugin list` | what is installed, at which version, from where, and what is wrong with it |
| `pawbar plugin update [name...]` | move to the newest version; no name means all of them |
| `pawbar plugin remove name` | delete it |

A version pinned with `@` stays put through `update`. To move it, `add` it
again with another version, or with none to follow the newest. If you edited
a plugin's files, `update` refuses rather than eat your changes, and `remove`
asks first.

A running bar picks up a change the next time the config is saved.

## Its options

`pawbar config defaults pomodoro` prints the defaults a plugin ships, as it
does for a built-in module. The plugin's `plugin.yaml` lists the rest:
options, placeholders, states and verbs, each with a line on what it does.
The [block keys](/docs/configuration#blocks), `states:` and `on:` work as
they do everywhere else.

`pawbar config check` checks the entry against all that, and says when a
program the plugin needs is missing.

Most options restart the plugin when you change them. One that its
`plugin.yaml` marks `live: true` changes while it runs, and can go under
`states:` too:

```yaml
- traffic:
    tick: 10s
    states:
      hover: { tick: 1s }
```

Setting any other plugin option under `states:` is a config error.

## Where they live

The first match wins:

| folder | for |
|---|---|
| `plugins/` next to `pawbar.yaml` | your own, and ones you cloned by hand |
| `$XDG_DATA_HOME/pawbar/plugins/`, usually `~/.local/share/pawbar/plugins/` | what `plugin add` installs |
| `pawbar/plugins/` in each of `$XDG_DATA_DIRS`, like `/usr/share/pawbar/plugins/` | distro packages |

`list` shows the ones you put there by hand. `update` and `remove` leave them
alone; you made that bed. A plugin cannot take the name of a built-in module.

## Running

One entry in the config is one process, shared by every monitor. Two entries
of the same plugin are two processes. An [`outputs:`
section](/docs/configuration#per-output-overrides) that changes the entry
gets that monitor a process of its own.

A plugin that exits draws as an error chip (`⚠name`) and is started again
after a second, then two, then four, up to 30. The rest of the bar does not
care. What it prints goes to
[the log](/docs/faq), and why it died is usually the last thing it printed.

A few plugins draw their own menus, in a terminal pawbar lends them. While
one is open pawbar checks on it every second, and kills a plugin that hangs or
chokes the terminal. That costs you the menu, not the bar.
