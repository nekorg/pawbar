# Testing and publishing

## Testing

`plugin run` runs a [plugin](/docs/writing-a-plugin) in the terminal, without a bar:

```sh
pawbar plugin run ./pomodoro -o work=10s
```

`-o` sets an option, and can be repeated. All messages are printed, and commands can be typed:

```
# type a verb to run it (toggle, menu), :hover, :mouse, :wake or :quit
> {"type":"init","protocol":1,"options":{"work":10},"monitors":[...]}
< {"type":"render","data":{"left":"00:10"},"states":[]}
= 󰔟 00:10
toggle
> {"type":"verb","name":"toggle","args":[],"button":"left","monitor":"TEST-1"}
< {"type":"render","data":{"left":"00:10"},"states":["running"]}
= 󰔟 00:10  (running)
```

| Line | Content |
|---|---|
| `>` | message to the plugin |
| `<` | message from the plugin |
| `=` | text the bar would show, with the states that are on |
| `!` | mistake, such as a placeholder that isn't declared |
| `\|` | output of `print` and stderr |
| `#` | note from `plugin run` |

These commands can be typed:

| Command | What it does |
|---|---|
| `toggle` | runs the verb with this name. Words after it are its arguments |
| `toggle @web` | runs the verb on the item with the id `web` |
| `:pick 2` | chooses the second row of the open menu |
| `:close` | closes the open menu |
| `:hover` | turns the `hover` state on or off. With items, `:hover @web` |
| `:mouse press right 10 5` | sends a mouse event. The kind is `press`, `release` or `motion`, and the button and position are optional |
| `:wake` | sends the message after a suspend |
| `:quit` | exits |

The exit status is 1 if there was a mistake, so `plugin run` can also be used in CI. It can't open
[custom menus](/docs/plugin-menus#custom-menus).

A running bar reads a changed `plugin.yaml` the next time the config is saved, and restarts the plugin. If
only the program was changed, the plugin isn't restarted. Stop its process, for example with
`pkill -f pomodoro.py`, and it's started again after a second.

## Publishing

A plugin is published as a git repository with `plugin.yaml` at the top. From GitHub, it's installed with
`pawbar plugin add author/project`. [Installing](/docs/plugins#installing) explains which version is used.

The rest depends on the kind of program:

- **Scripts** are used directly from the repository. A Python plugin also has to contain `pawbar.py`.
- **Compiled programs** are attached to the GitHub release. The files are named after the command, with the
  system and the architecture at the end. For `command: ./pomodoro`, they are `pomodoro-linux-amd64`,
  `pomodoro-linux-arm64` and `pomodoro-freebsd-amd64`. Don't commit the binary to the repository. `plugin add` downloads the one for the
  system it runs on.

Nothing from the repository is run during the installation, so a program can't be compiled there. Binaries are
only downloaded from GitHub. On other hosts, the program has to be in the repository.
