# Plugin menus

A verb of a [plugin](/docs/writing-a-plugin) can open a menu. Most menus are a list of rows, which is drawn by
pawbar. A plugin can also draw a [custom menu](#custom-menus) in a terminal.

Both require `menu: true` for the verb in [`plugin.yaml`](/docs/plugin-yaml#verbs), and have to be opened within
5 seconds of the click. The [menu theme](/docs/mouse#menu-theme) and the
[position](/docs/mouse#where-menus-open) come from the config.

## Rows

In Python, the function of the verb returns a list of [rows](/docs/sdk-python#row). In Go, it calls `v.Menu`.
The rows of a submenu are part of the row in `submenu`, or they are loaded when the submenu is opened:

::: code-group

```python [Python]
@bar.verb
def servers(v):
    return [
        Row("reload", "Reload", keep_open=True),
        Row(separator=True),
        Row("db", "Databases", submenu=True),
    ]

@bar.load
def load(id):
    return [Row("db1", "db1"), Row("db2", "db2")]
```

```go [Go]
bar.Verb("servers", func(v pawbar.Verb) {
	rows := []pawbar.Row{
		{ID: "reload", Label: "Reload", KeepOpen: true},
		{Separator: true},
		{ID: "db", Label: "Databases", Submenu: true},
	}
	v.Menu(rows...)
})

bar.Load(func(id string) []pawbar.Row {
	return []pawbar.Row{
		{ID: "db1", Label: "db1"},
		{ID: "db2", Label: "db2"},
	}
})
```

:::

Submenus can be nested up to 8 levels deep, and `load` has to return the rows within 2 seconds. When a row is
chosen, [`picked`](/docs/sdk-python#bar-picked) is called with its `id`.

## Changing an open menu

[`v.menu`](/docs/sdk-python#verb-menu) returns the open menu, and `update` replaces its rows. This is useful
for content that takes longer to load:

```python
@bar.verb
def networks(v):
    menu = v.menu([Row(label="Scanning...", disabled=True)])

    def show(names):
        menu.update([Row(id=n, label=n) for n in names])

    bar.background(scan, show)    # scan() returns the names
```

## Custom menus

A custom menu is a kitty panel, and the plugin draws in its terminal. All features of kitty are available,
including images, the mouse and the keyboard protocol, and any TUI library can be used. This is the example
plugin `cores`, in [Python](https://github.com/nekorg/pawbar/blob/main/sdk/python/examples/cores/cores.py) and
[Go](https://github.com/nekorg/pawbar/blob/main/sdk/go/examples/cores/main.go):

![A click on the module opens a wide menu with a graph of the last minute and a small bar for every CPU core](/shots/plugin-cores.webp)

[`v.draw`](/docs/sdk-python#verb-draw) opens the menu, and calls `paint` with a
[`Canvas`](/docs/sdk-python#canvas) when the terminal is ready. This smaller example displays a clock with
`curses`:

```python
import curses
import time

@bar.verb
def clock(v):
    v.draw(12, 3, paint)

def paint(canvas):
    curses.wrapper(loop, canvas)

def loop(screen, canvas):
    curses.use_default_colors()   # the background of the menu
    curses.curs_set(0)
    curses.set_escdelay(25)
    screen.timeout(1000)
    while True:
        top, _, _, left = canvas.theme.padding
        screen.erase()
        screen.addstr(top + 1, left + 2, time.strftime("%H:%M:%S"))
        screen.refresh()
        canvas.ready()
        if screen.getch() in (27, ord("q")):   # Esc or q
            return
```

The width and height don't include the padding from the menu theme, which the program has to leave empty.

`paint` is responsible for some things that pawbar handles in other menus:

- The menu is hidden until `canvas.ready()` is called, or for 0.4 seconds without the call.
- All keys are sent to the terminal, including <kbd>Esc</kbd>. The menu is closed when `paint` returns.
- A click outside closes the menu at any time. In Python, this raises `SystemExit` in `paint`. In Go,
  `c.Context()` is canceled, and `paint` has to return.
- `paint` runs at the same time as the other functions, so it has to access their variables through
  [`bar.do`](/docs/sdk-python#bar-do).
- A menu that was [opened by hovering](/docs/mouse#menus-on-hover) is closed when the pointer leaves it. The
  program has to report this with [`canvas.pointer(False)`](/docs/sdk-python#canvas-pointer), and the loss of
  the keyboard focus with [`canvas.focus(False)`](/docs/sdk-python#canvas-focus). The code of `cores` shows
  both.
- When the size or the theme changes, the program receives the signal `SIGWINCH`. TUI libraries then draw
  again.

## TUI libraries

In Python, stdin and stdout are the terminal of the menu while `paint` runs, so `print` also writes to the
menu. `bar.log` still writes to the log. In Go, the library has to be started with the terminal of the canvas
`c`:

| Library | Setup |
|---|---|
| curses, textual, urwid | works without any setup |
| prompt_toolkit | run each menu inside `with create_app_session():`, otherwise the second menu uses the closed terminal of the first |
| bubbletea | `tea.WithInput(c.File())`, `tea.WithOutput(c.File())` and `tea.WithContext(c.Context())` |
| tcell | `tcell.NewDevTtyFromDev(c.Path())` |
| vaxis | `vaxis.Options{WithTTY: c.Path()}` |
