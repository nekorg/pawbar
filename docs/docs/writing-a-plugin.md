---
prev:
  text: 'Writing a module'
  link: '/docs/writing-a-module'
next:
  text: 'Plugin protocol'
  link: '/docs/plugin-protocol'
---
# Writing a plugin

A plugin is a folder with a program and a `plugin.yaml` that describes it.
The program writes JSON lines to stdout to say what there is to show, and
reads JSON lines from stdin to hear what the user did. Any language that can
print can do this. Yes, that one too.

You supply the values. pawbar does the styling, layout, states, bindings,
menus, hot reload and error reporting, on every monitor.

**Plugin or [module](/docs/writing-a-module)?** A module is Go, compiled into
pawbar, and gets there by a pull request. A plugin is yours: your repo, your
language, your release schedule, your problem.

## The smallest one

Put this in `~/.config/pawbar/plugins/load/`:

```
load/
├── plugin.yaml
└── load.sh
```

`plugin.yaml`:

```yaml
name: load
doc: load average
command: ./load.sh
protocol: 1
placeholders:
  load: load over the last minute
defaults:
  format: "󰓅 {load}"
```

`load.sh`, which has to be executable:

```sh
#!/bin/sh
while :; do
  read -r one _ < /proc/loadavg
  echo '{"type":"render","data":{"load":"'"$one"'"}}'
  sleep 5
done
```

Add `- load` to your config. That is a complete plugin. It never reads a
word pawbar says to it, which is allowed, if a little rude. A user can
restyle it, bind buttons on it and put `{load}` in an expression, and gets a
config error with a line number for `{laod}`.

## With an SDK

Anything with clicks, options or menus has to listen as well. There are SDKs
for Python and Go that do the talking. You hand them functions, and they call
them one at a time and render after each, so your variables need no locks.

| | get it | needs |
|---|---|---|
| Python | copy [`pawbar.py`](https://github.com/nekorg/pawbar/blob/main/sdk/python/pawbar.py) next to your program | Python 3.9, nothing from pip |
| Go | `go get github.com/nekorg/pawbar/sdk/go` | Go 1.25, nothing but the standard library |

Any other language can speak [the protocol](/docs/plugin-protocol) directly.
It is small, and was made to be typed by hand.

Here is a pomodoro timer. A click starts and pauses it, a right click opens a
menu to pick a length.

`plugin.yaml`:

<<< @/../sdk/python/examples/pomodoro/plugin.yaml

The program:

::: code-group

<<< @/../sdk/python/examples/pomodoro/pomodoro.py [Python]

<<< @/../sdk/go/examples/pomodoro/main.go [Go]

:::

`toggle` and `menu` are verbs. `plugin.yaml` declares them, `on:` binds them
to buttons, and the user can bind them to other ones. `running` is a state,
and what it looks like is the user's business, starting from your `defaults`.

## What you can hand over

| Python | Go | runs |
|---|---|---|
| `@bar.init` | `bar.Init(fn)` | first, once the options are known |
| `@bar.every(1)` | `bar.Every(d, fn)` | every so often |
| `@bar.every("tick")` | `bar.EveryOption("tick", fn)` | as often as that duration option says, following it when it is live |
| `@bar.verb` | `bar.Verb("name", fn)` | when a binding asks for the verb |
| `@bar.render` | `bar.Render(fn)` | after each of the others, to say what the module shows |
| `@bar.render_each` | `bar.RenderEach(fn)` | the same, once per monitor |
| `@bar.picked` | `bar.Picked(fn)` | when a row of a list menu is chosen |
| `@bar.load` | `bar.Load(fn)` | when a submenu opens that has no rows yet |
| `@bar.hover`, `@bar.mouse` | `bar.Hover(fn)`, `bar.Mouse(fn)` | on the pointer; ask for it under `events:` |
| `@bar.options_changed` | `bar.OptionsChanged(fn)` | when a live option changed |
| `@bar.monitors_changed` | `bar.MonitorsChanged(fn)` | when a monitor came, went or changed |
| `@bar.wake` | `bar.Wake(fn)` | after resume from suspend |
| `@bar.stop` | `bar.Stop(fn)` | before the plugin exits; it has two seconds |

A Python verb is named after its function, with `_` standing in for `-`.
`@bar.verb("print")` names it something else.

In Python, `render` can return a plain dict when there are only placeholders
to fill. An empty `Render` hides the module.

The current options are in `bar.options` (Go: `bar.Options()`) and the
monitors in `bar.monitors` (`bar.Monitors()`). Options arrive ready to use:
defaults filled in, durations as seconds, colors as `#rrggbb` with the theme's
names looked up.

## Slow work

While one of your functions runs, the others wait, and so does the user who
just clicked. Anything that touches a network belongs in the background:

::: code-group

```python [Python]
@bar.every(600)
def refresh():
    bar.background(fetch, show)   # fetch() in a thread, then show(result) in turn

def show(result):
    global weather
    weather = result
```

```go [Go]
bar.Every(10*time.Minute, func() {
	go func() {
		w, err := fetch()
		bar.Do(func() { // in turn, like everything else
			if err != nil {
				bar.Error(err.Error())
				return
			}
			weather = w
		})
	}()
})
```

:::

## When it goes wrong

`bar.error("no network")` (Go: `bar.Error`) puts the error chip in place of
the module, until another of your functions has run without calling it.

An exception nobody catches, or a panic, ends the plugin. pawbar puts up the
chip, logs the traceback and starts it again after a second, doubling up to 30.
For a bug that is the right thing to happen. For a server that is down, call
`error`.

`print` is safe with either SDK, and goes to pawbar's log.

## Menus

Mark the verb `menu: true` in `plugin.yaml` and give it rows, as the pomodoro
does. pawbar draws them, handles the keyboard, and puts the menu where the
user's [`align`](/docs/configuration#where-menus-open) wants it.

| row | |
|---|---|
| `id` | comes back to `picked` |
| `label`, `glyph`, `icon` | the text, a character before it, a picture before it |
| `toggle`, `checked` | `check` or `radio`, and whether it is on |
| `submenu` | more rows, or `true` to have `load` asked for them when it opens |
| `keep_open` | choosing it does not close the menu |
| `disabled`, `separator` | can't be chosen; a line with nothing else |

`v.menu(rows)` (Go: `v.Menu(rows...)`) returns the open menu, for changing the
rows with `update` while it is up.

## Menus you draw yourself

Or take the whole menu. pawbar opens a kitty panel and hands you its terminal,
with images, the mouse and the keyboard protocol, and any TUI library runs in
it. This one is a clock:

```python
import curses
import time

@bar.verb
def clock(v):
    v.draw(12, 3, paint)              # cells

def paint(canvas):
    curses.wrapper(loop, canvas)

def loop(screen, canvas):
    curses.set_escdelay(25)
    screen.timeout(1000)
    while True:
        screen.erase()
        screen.addstr(canvas.theme.padding[0] + 1, canvas.theme.padding[3] + 2, time.strftime("%H:%M:%S"))
        screen.refresh()
        canvas.ready()                # drawn, show it
        if screen.getch() in (27, ord("q")):
            return                    # closes the menu
```

You ask for the size of your content. The padding of the user's menu theme
comes on top, and `theme` says how much of it to leave free, along with the
colors other menus use.

The terminal is stdin and stdout for as long as `paint` runs. In Go, `paint`
gets a `*pawbar.Canvas`, and libraries take the terminal from that:

| library | how |
|---|---|
| bubbletea | `tea.WithInput(c.File()), tea.WithOutput(c.File()), tea.WithContext(c.Context())` |
| tcell | `tcell.NewDevTtyFromDev(c.Path())` |
| vaxis | `vaxis.Options{WithTTY: c.Path()}` |
| curses, textual, urwid | nothing, they find it |
| prompt_toolkit | wrap each menu in `with create_app_session():`, or the second one gets the first one's dead terminal |

The rules of the house:

- **Return to close.** Esc is a key like any other here, so closing on it is
  up to you.
- **Get out when the menu closes.** The user can click elsewhere at any time.
  Python raises `SystemExit` in `paint`; in Go `c.Context()` ends and `paint`
  has to return.
- **`paint` runs beside your other functions**, in Python on the main thread.
  Read their variables through `bar.do(fn)` (Go: `bar.Do`).
- **Call `ready` after the first frame.** Until then the menu stays hidden,
  so nobody watches you draw. After 0.4 seconds it is shown regardless.
- **Pass on the pointer, for menus opened by hovering.** pawbar cannot see
  into your terminal, so such a menu only closes on leaving if you call
  `canvas.pointer(False)`, and `canvas.focus(...)` likewise. The `cores` example shows how.

`cores`, a cpu graph with its menu drawn by hand, is there in
[Python](https://github.com/nekorg/pawbar/blob/main/sdk/python/examples/cores/cores.py)
and [Go](https://github.com/nekorg/pawbar/blob/main/sdk/go/examples/cores/main.go).

## `plugin.yaml`

`name`, `command` and `protocol` are required. The rest is there when you need
it.

| key | what |
|---|---|
| `name` | what goes in the config: lowercase letters, digits and `_`. Not the name of a built-in module |
| `doc` | one line on what it shows |
| `command` | the program and its arguments, as text or a list. With a `/` it is a file in the plugin's folder, without one it comes from `PATH` |
| `protocol` | `1` |
| `version`, `homepage` | for whoever reads the file; `plugin add` goes by git tags |
| `requires` | programs it needs. `plugin add` and `config check` say which are missing |
| `options` | see below |
| `placeholders` | `name: what it is`. A time is `{ type: time, doc: ... }`, sent as unix seconds, and takes a strftime spec |
| `open_placeholders` | `true` if the names are only known while running. Turns off the typo check for formats |
| `states` | `name: when it is on` |
| `verbs` | `name: what it does`, or `{ doc: ..., menu: true }` for one that opens a menu, `smooth: true` for fractions of a scroll step |
| `items` | `true` for a row of separately styled things, like `ws` |
| `events` | `[hover, mouse]`, to hear about the pointer beyond the bindings |
| `effects` | [shader effects](/docs/effects) it drives, like `[meter]` |
| `defaults` | how it looks out of the box, in the same syntax as an entry in `pawbar.yaml` |

An option is `{ type: ..., doc: ... }`. The types are `string`, `int`,
`number`, `bool`, `duration`, `percent`, `color`, `list`, and `choice` with
`values: [a, b]`. An option without a value in `defaults` has to be set by the
user. Changing an option restarts the plugin, unless it is marked `live: true`.

`defaults` can bind verbs, style states and set the options. Use the theme's
names, like `@active`, and the plugin looks at home in a config you have never
seen.

An edited `plugin.yaml` is read again when the config is saved.

## Items

For things like workspaces or tray icons, where each has its own states and
clicks, set `items: true` and render a list:

```python
return Render(items=[
    Item("web", {"name": "web"}, states=["active"]),
    Item("db", {"name": "db"}, icon=Icon("postgresql")),
])
```

A click on one arrives with its id as `v.item`. The user styles them under
`item:`, `gap` and `separator` go between them, and your `defaults` do the
same:

```yaml
defaults:
  format: "{name}"
  item:
    states: { active: { fg: "@active" } }
```

An icon is a name from the icon theme, a `path` in the plugin's folder, or the
bytes of a `png`.

## Effects

List the effect in `effects:` and set its values in the render:

```python
return Render({"level": 40}, effects={"meter": {"level": 0.4}})
```

`bar.trigger("ripple")` fires one once. Your own shaders go in the plugin's
`effects/` folder, and `effects/tomato.slang` in `pomodoro` is called
`pomodoro.tomato`. Users still tune effects or turn them off, and most
have shaders off to begin with, so never say anything with an effect alone.

## Trying it

```sh
pawbar plugin run ./pomodoro -o work=10s
```

runs it in your terminal without a bar, and shows every message both ways.
Lines with `=` are what the bar would show, and `!` is a mistake.

| type | to |
|---|---|
| `toggle` | run that verb; words after it are its arguments |
| `toggle @web` | run it on the item `web` |
| `:pick 2`, `:close` | choose a row of the open menu, or close it |
| `:hover`, `:mouse press`, `:wake` | pretend those happened |
| `:quit` | stop |

It exits with `1` if the plugin made a mistake, so a CI job can run it. Menus
you draw yourself need a real bar.

## Publishing

Push the folder to a git repo with `plugin.yaml` at the top. `pawbar plugin add
you/project` installs the newest GitHub release, or on other hosts the highest
version tag. Without any it takes the default branch.

- **A script:** that's it. Commit `pawbar.py` too if you use it.
- **A compiled program:** do not commit the binary. Attach it to the release
  as `<command>-linux-amd64` and `<command>-linux-arm64`. For `command:
  ./pomodoro` that is `pomodoro-linux-amd64`. pawbar downloads the right one.

Nothing of yours runs during the install. A plugin that needs a build step
needs a release.
