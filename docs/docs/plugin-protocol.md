---
prev:
  text: 'Writing a plugin'
  link: '/docs/writing-a-plugin'
next: false
---
# Plugin protocol

What pawbar and a [plugin](/docs/writing-a-plugin) say to each other, for
people writing their own bindings or none at all. The Python and Go SDKs speak
this for you.

pawbar starts `command` in the plugin's folder, writes to its stdin and reads
its stdout. Five rules:

1. **One JSON object per line**, each with a `type`. Flush after every line.
   A language that buffers stdout into a pipe will otherwise sit on your
   renders until hell freezes over.
2. **A render says everything.** It replaces the one before. There are no
   partial updates.
3. **Ignore what you don't know.** New fields and messages are not a new
   protocol.
4. A line that is not JSON is logged and skipped. stderr goes to the log. A
   line over 1 MiB ends the plugin.
5. **When stdin closes, exit.** SIGTERM comes along with it, SIGKILL two
   seconds later.

The same thing as a JSON Schema is in
[`sdk/protocol.schema.json`](https://github.com/nekorg/pawbar/blob/main/sdk/protocol.schema.json).
pawbar's tests hold it to that file.

## A plugin without an SDK

The [pomodoro](/docs/writing-a-plugin#with-an-sdk) again, in plain Python:

```python
#!/usr/bin/env python3
import json, select

def send(**msg):
    print(json.dumps(msg), flush=True)

pawbar = open(0, "rb", buffering=0)    # unbuffered, or select misses lines
work = left = 0
running = False

while True:
    if select.select([pawbar], [], [], 1)[0]:
        line = pawbar.readline()
        if not line:
            break                      # pawbar closed the pipe: we're done
        msg = json.loads(line)
        if msg["type"] == "init":
            work = left = int(msg["options"]["work"])
        elif msg["type"] == "verb" and msg["name"] == "toggle":
            running = not running
        elif msg["type"] == "verb" and msg["name"] == "menu":
            send(type="menu", open=msg["open"], items=[
                {"id": "reset", "label": "Start over"},
                {"id": "25", "label": "25 minutes", "toggle": "radio", "checked": work == 1500},
                {"id": "50", "label": "50 minutes", "toggle": "radio", "checked": work == 3000}])
        elif msg["type"] == "menu_click":
            if msg["id"] != "reset":
                work = int(msg["id"]) * 60
            left = work
    elif running and left:
        left -= 1
    send(type="render",
         data={"left": f"{left // 60:02}:{left % 60:02}"},
         states=["running"] if running else [])
```

## What pawbar sends

| type | when | fields |
|---|---|---|
| `init` | once, first | `protocol`, `options`, `monitors` |
| `verb` | a binding ran | `name`, `args`, `button`, `monitor`, `item`, `hover`, `steps`, `open` |
| `options` | a `live` option changed | `options`, all of them |
| `hover` | the pointer came or went | `monitor`, `item`, `in` |
| `mouse` | any mouse event | `monitor`, `item`, `kind`, `button`, `x`, `y` |
| `monitors` | one came, went or changed | `monitors` |
| `wake` | the machine resumed from suspend | |
| `menu_click` | a row was chosen | `open`, `id` |
| `menu_load` | a submenu opened that has no rows yet | `open`, `id` |
| `menu_closed` | the menu is gone, whatever the reason | `open` |
| `menu_tty` | your drawn menu has a terminal | [see below](#menus-you-draw-yourself) |
| `ping` | every second while your drawn menu is open | |

Fields with nothing to say are left out.

```json
{"type":"init","protocol":1,"options":{"work":1500},"monitors":[{"name":"eDP-1","width":1440,"height":900,"scale":2,"cell_width":9.5,"cell_height":19}]}
{"type":"verb","name":"toggle","args":[],"button":"left","monitor":"eDP-1"}
```

- **Options** arrive with the defaults filled in. A duration is seconds, a
  color `#rrggbb` with names from the theme looked up.
- **Monitors** are the ones showing this plugin. `cell_width` and
  `cell_height` are one text cell in pixels.
- **`hover` and `mouse`** only come if `events:` in `plugin.yaml` lists them.
  Hover styling and bindings work without.
- **`mouse`** has a `kind` of `press`, `release`, `move` or `wheel`, and `x`
  and `y` in pixels from the item's top left. It comes on top of the bindings,
  not instead of them. A click runs its binding on release, so `press` and
  `release` both arrive before the `verb`.
- **`verb`** has `hover: true` when the resting pointer ran it, `steps` for a
  `smooth` one, and `open` for one with `menu: true`.

## What a plugin sends

| type | does | fields |
|---|---|---|
| `render` | replaces what is shown | `data`, `states`, `items`, `icon`, `effects`, `monitor` |
| `trigger` | fires an effect once | `effect`, `item`, `set` |
| `menu` | opens a list menu, or updates the open one | `open`, `items` |
| `submenu` | answers `menu_load` | `open`, `id`, `items` |
| `menu_draw` | asks for a menu you draw yourself, or resizes it | `open`, `width`, `height` |
| `menu_ready` | the first frame is drawn | `open` |
| `menu_focus`, `menu_pointer` | the keyboard or the pointer came or went | `open`, `in` |
| `menu_close` | closes it | `open` |
| `error` | shows the error chip until the next render | `text` |
| `pong` | answers `ping` | |

## `render`

```json
{"type":"render","data":{"left":"24:59","round":2},"states":["running"]}
```

- `data` fills the placeholders with text, numbers and booleans. A placeholder
  of type `time` is unix seconds.
- `states` lists the ones that are on.
- `monitor` limits it to one monitor. Without it they all get it.
- `{"type":"render"}`, with nothing in it, hides the module.

A placeholder, state or effect that `plugin.yaml` does not list gets a warning
in the log. Renders that come faster than the bar draws are dropped, except
for the newest.

With `items: true` in `plugin.yaml` it is a list instead, and each one has an
`id`, which comes back as `item` with whatever happens to it:

```json
{"type":"render","items":[{"id":"web","data":{"name":"web"},"states":["active"]},{"id":"db","data":{"name":"db"},"icon":{"name":"postgresql","cells":2}}]}
```

`icon` has a `name` from the icon theme, a `path` in the plugin's folder, or a
`png` in base64, and is `cells` wide, 2 if left out. It goes before the text.
An item with an `icon` and no `data` is only the icon.

`effects` has the values of each effect by its name, next to `data`:

```json
{"type":"render","data":{"level":40},"effects":{"meter":{"level":0.4}}}
```

A value is a number, a list of numbers, a color, or base64 for a `Bulk` one.
The effect's own [state fields](/docs/effects) go in the same place. One that
starts again on every write does so when its value changes; to restart it with
the same value, use `trigger`:

```json
{"type":"trigger","effect":"meter","set":{"peak":0.8}}
```

With items, `effects` goes in each item and `trigger` names the `item`.

## List menus

A verb with `menu: true` arrives with an `open` number. Use it in every
message about that menu. `>` is pawbar, `<` the plugin:

```
> {"type":"verb","name":"menu","args":[],"button":"left","open":7,"monitor":"eDP-1"}
< {"type":"menu","open":7,"items":[{"id":"home","label":"Home VPN","toggle":"radio","checked":true},{"separator":true},{"id":"more","label":"More","submenu":true}]}
> {"type":"menu_load","open":7,"id":"more"}
< {"type":"submenu","open":7,"id":"more","items":[{"id":"work","label":"Work VPN"}]}
> {"type":"menu_click","open":7,"id":"work"}
> {"type":"menu_closed","open":7}
```

What a row can have is [listed here](/docs/writing-a-plugin#menus).

- A menu only opens in answer to a verb, within 5 seconds.
- `menu` with the same `open` replaces the rows. `submenu` does it for a
  submenu, any time.
- A submenu waits 2 seconds for its rows. A row that opens one needs an `id`
  only when it loads them.
- `menu_closed` also comes for a menu that never made it to the screen: the
  click closed the one that was open, or you were too late.

## Menus you draw yourself

```
> {"type":"verb","name":"player","args":[],"button":"left","open":8,"monitor":"eDP-1"}
< {"type":"menu_draw","open":8,"width":40,"height":12}
> {"type":"menu_tty","open":8,"path":"/dev/pts/9","width":44,"height":14,"px_width":792,"px_height":532,"keyboard":true,"theme":{...}}
< {"type":"menu_ready","open":8}
```

Between the last two, the plugin opens `/dev/pts/9`, puts it in raw mode and
draws. `menu_draw` asks for the size of your content. `width` and `height` in
`menu_tty` are the whole terminal, with the theme's padding around it.

`theme` is the user's [`theme.menus`](/docs/configuration#theme-menus):

```json
{"fg":"#d8dee9","bg":"#1c1f26","hover":{"bg":"#2b303b"},"pressed":{},"disabled":{},"padding":[1,2,1,2],"colors":{"accent":"#88c0d0"}}
```

`hover`, `pressed` and `disabled` are how rows look, `padding` is the cells to
leave free (top, right, bottom, left), and `colors` has the named ones.

The terminal is a real kitty and `TERM` says so. What pawbar cannot do from
outside is your job:

1. Send `menu_close` on Esc.
2. Answer `ping` with `pong`.
3. On `menu_closed`, close the terminal and leave it alone.
4. Turn on focus reporting (mode `1004`) and the pointer (`1003` and `1016`),
   and pass changes on as `menu_focus` and `menu_pointer`. The pointer has left
   when the button code has 256 in it. A menu opened by hovering depends
   on this to close.

`menu_tty` comes again, with the same path, when the size or the theme changed
or a click gave a hovered menu the keyboard. **There is no SIGWINCH.** A library
that waits for one needs you to raise it yourself.

A click that closes your menu, or keeps a hovered one, still sends a `verb`
with a new `open`, and that number gets its own `menu_closed`. Check the number
before letting go of the terminal.

| too slow | what happens |
|---|---|
| no `menu_ready` for 2 seconds | the menu closes, with a line in the log |
| no `pong` for 3 seconds | the plugin is killed |
| the terminal itself is stuck for a second, say under a flood of images | the plugin is killed |
