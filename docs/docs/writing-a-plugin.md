# Writing a plugin

A plugin is a folder with a program and the file `plugin.yaml`. The program is started by pawbar and exchanges
messages with it over stdin and stdout, one JSON object per line. It can be written in any programming
language. There are SDKs for Python and Go.

The program only sends values. Formats, colors, states, mouse bindings and the error chip work like in a
[built-in module](/docs/modules), without any code in the plugin.

For a script that only prints text, the [`exec`](/docs/modules/exec) module is enough. [Plugins](/docs/plugins)
explains how plugins are installed and configured.

## A minimal plugin

This plugin displays the load average. It's a folder with two files in `~/.config/pawbar/plugins/`:

```
load/
├── plugin.yaml
└── load.sh
```

[`plugin.yaml`](/docs/plugin-yaml) declares the placeholder `load` and contains the default format:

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

`load.sh` sends the value every 5 seconds. The file has to be executable:

```sh
#!/bin/sh
while :; do
  read -r one _ < /proc/loadavg
  echo '{"type":"render","data":{"load":"'"$one"'"}}'
  sleep 5
done
```

`- load` in the config adds the module to the bar.

This script never reads its stdin. That's allowed, albeit a little rude.

## With an SDK

| SDK | Installation | Requires |
|---|---|---|
| Python | copy [`pawbar.py`](https://github.com/nekorg/pawbar/blob/main/sdk/python/pawbar.py) into the folder of the plugin | Python 3.9 |
| Go | `go get github.com/nekorg/pawbar/sdk/go` | Go 1.25 |

Both only use the standard library of their language. For other languages, the
messages are documented in [Plugin protocol](/docs/plugin-protocol).

This example is a pomodoro timer. A left click starts and pauses it, and a right click opens a menu with
two lengths:

![A click starts a 50 minute timer, which turns red and counts down. A menu below it switches to 25 minutes](/shots/plugin-pomodoro.webp)

Its `plugin.yaml`:

<<< @/../sdk/python/examples/pomodoro/plugin.yaml

The program:

::: code-group

<<< @/../sdk/python/examples/pomodoro/pomodoro.py [Python]

<<< @/../sdk/go/examples/pomodoro/main.go [Go]

:::

`toggle` and `menu` are verbs, which is the name for [actions](/docs/mouse#actions) in `plugin.yaml` and in the
messages. The program only sends whether the state `running` is on. Its style comes from `defaults` and the
config.

## Functions

The functions of a plugin are registered with a decorator in Python, and with a method in Go. All of them are
optional. The pages [Python SDK](/docs/sdk-python) and [Go SDK](/docs/sdk-go) list all functions and types.
The links below lead to the Python page, and the Go page has the same sections.

The functions are called one after another, never at the same time, so they can use the same variables without
locks. `render` is called after each of them.

### Verbs

The function of a verb is called with a [`Verb`](/docs/sdk-python#verb), which contains the arguments of the
binding, the button, the monitor and the [item](#items). With this verb, the binding `left: add` adds 1 to a
counter, and `right: add 5` adds 5:

::: code-group

```python [Python]
@bar.verb
def add(v):
    global count
    count += int(v.args[0]) if v.args else 1
```

```go [Go]
bar.Verb("add", func(v pawbar.Verb) {
	n := 1
	if len(v.Args) > 0 {
		n, _ = strconv.Atoi(v.Args[0])
	}
	count += n
})
```

:::

Mouse bindings and the `hover` state don't require any code. Other pointer events are sent to the functions
[`hover`](/docs/sdk-python#bar-hover) and [`mouse`](/docs/sdk-python#bar-mouse), if they are listed under
`events` in `plugin.yaml`.

### Rendering

`render` returns a [`Render`](/docs/sdk-python#render) with the placeholders, the states that are on, an
[icon](#icons), parameters of [effects](#effects), or a list of [items](#items). In Python, a dict with only
the placeholders is enough:

```python
@bar.render
def render():
    return {"count": count}
```

A `Render` always describes the whole module, so a state that is missing is turned off. A `Render` without
any fields hides the module.

[`render_each`](/docs/sdk-python#bar-render-each) is called once for each monitor, for modules with different
values on each monitor.

### Options and monitors

The [options](/docs/plugin-yaml#options) are read from `bar.options`, and in Go with a
[method for their type](/docs/sdk-go#reading-options):

::: code-group

```python [Python]
work = bar.options["work"]    # in seconds
```

```go [Go]
work := bar.Options().Duration("work")
```

:::

`bar.monitors` is the list of [monitors](/docs/sdk-python#monitor) with this plugin.

## Background work

While one function runs, all others wait, including the ones for clicks. Slow work, such as a network
request, should run in a thread or goroutine:

::: code-group

```python [Python]
@bar.every(600)
def refresh():
    bar.background(fetch, show)

def fetch():          # runs in a thread
    with urllib.request.urlopen("https://example.com/now") as r:
        return r.read().decode().strip()

def show(result):     # called like the other functions
    global weather
    weather = result
```

```go [Go]
bar.Every(10*time.Minute, func() {
	go func() {
		w, err := fetch()
		bar.Do(func() { // called like the other functions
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

[`bar.do`](/docs/sdk-python#bar-do) runs a function in turn with the others and renders the module again. A
thread or goroutine has to use it to read or change the variables of the other functions.

[`bar.background`](/docs/sdk-python#bar-background) exists only in Python. It runs `fetch` in a new thread,
and then `show` with the result through `bar.do`. Your own threads work as well, with two differences:

- An exception in `background` ends the plugin, so the error chip is shown and the plugin is started again.
  An exception in your own thread only ends that thread, so the module continues to show the old value.
- Your own threads should be started with `daemon=True`. Otherwise they prevent the process from exiting,
  until it's killed after 2 seconds.

### Event sources

A thread or goroutine can also wait for events, for example on a socket or on the output of another program,
and call `do` for each one. In this example, `playerctl` prints a line whenever the song changes:

::: code-group

```python [Python]
@bar.init
def init():
    bar.background(listen)

def listen():         # runs in a thread
    p = subprocess.Popen(
        ["playerctl", "-F", "metadata", "title"],
        stdout=subprocess.PIPE, text=True)
    for line in p.stdout:
        bar.do(lambda: update(line.strip()))

def update(text):     # called like the other functions
    global title
    title = text
```

```go [Go]
bar.Init(func(pawbar.Options) {
	go func() {
		p := exec.Command("playerctl", "-F", "metadata", "title")
		out, err := p.StdoutPipe()
		if err == nil {
			err = p.Start()
		}
		if err != nil {
			bar.Do(func() { bar.Error(err.Error()) })
			return
		}
		for lines := bufio.NewScanner(out); lines.Scan(); {
			bar.Do(func() { title = lines.Text() })
		}
	}()
})
```

:::

## Errors

[`bar.error`](/docs/sdk-python#bar-error) shows the [error chip](/docs/faq#error-chip) in place of the
module, until the next function call without an error. Use it for problems that can be expected, such as a
server that can't be reached.

An uncaught exception or a panic ends the plugin. The error chip is shown, the traceback is written to the
[log](/docs/faq#log), and the plugin is [started again](/docs/plugins#running).

Output of `print` is writen to the log as well. The SDKs redirect it, so it doesn't mix with the messages on
stdout.

## Items

A module can also be a list of items, such as workspaces or tray icons. Each [`Item`](/docs/sdk-python#item)
has its own states and effects. This requires `items: true` in `plugin.yaml`:

```python
@bar.render
def render():
    return Render(items=[
        Item("web", {"name": "web"}, states=["active"]),
        Item("db", {"name": "db"}, icon=Icon("postgresql")),
    ])
```

When an item is clicked, `v.item` is its `id`.

In the config and in `defaults`, the style of the items is set under [`item`](/docs/styling#items):

```yaml
defaults:
  format: "{name}"
  gap: 1
  item:
    states: { active: { fg: "@active" } }
```

## Icons

An [`Icon`](/docs/sdk-python#icon) is displayed before the text of the module, an item or a menu row. It's a
name in the icon theme, an SVG or PNG file in the folder of the plugin, or the content of a PNG file:

```python
Icon("firefox")
Icon(path="icons/tomato.svg")
Icon(png=cover, cells=4)
```

## Effects

The parameters of [effects](/docs/effects) are part of the `Render`. The effects have to be listed under
`effects` in `plugin.yaml`. In this example, [`meter`](/docs/effects#meter) displays the value of `level`:

```python
@bar.render
def render():
    return Render({"level": 40}, effects={"meter": {"level": 0.4}})
```

[`bar.trigger("ripple")`](/docs/sdk-python#bar-trigger) starts an effect that runs once, such as
[`ripple`](/docs/effects#ripple).

A plugin can contain its own [shaders](/docs/writing-an-effect) in the folder `effects/`. Their names start
with the name of the plugin, so `effects/tomato.slang` in `pomodoro` is listed as `pomodoro.tomato`. A
running bar has to be restarted to load a new shader.

Effects are off if shaders aren't enabled, and they can be turned off in the config. Everything that an effect
displays should also be visible without it, for example with a state.
