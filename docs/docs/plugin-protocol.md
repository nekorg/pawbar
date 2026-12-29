# Plugin protocol

This page describes the messages between pawbar and a [plugin](/docs/writing-a-plugin). The SDKs for
[Python](/docs/sdk-python) and [Go](/docs/sdk-go) handle them, so the protocol is only necessary for plugins
without an SDK, or for an SDK in another language.

## Basics

The `command` from [`plugin.yaml`](/docs/plugin-yaml) is started in the folder of the plugin. pawbar writes
messages to its stdin, and reads messages from its stdout.

- Each message is a JSON object on one line, with the type of the message in `type`. A plugin that sends a
  line over 1 MiB is stopped and started again.
- stdout has to be flushed after every message. Most languages buffer the output to a pipe, so without a
  flush, the messages arrive late or not at all.
- stdout can only be used for messages. Any other line is skipped and written to the [log](/docs/faq#log),
  and so is everything on stderr.
- Unknown messages and fields have to be ignored, because new ones can be added without a new version of the
  protocol.
- Optional fields without a value are left out. For example, `item` is only sent for modules with items.
- The plugin has to exit when its stdin is closed. It also receives `SIGTERM` at the same time, and `SIGKILL`
  after 2 seconds.
- A plugin that exits earlier is [started again](/docs/plugins#running), even if the exit status is 0.
- Messages to a plugin that doesn't read its stdin are dropped when the pipe is full and 256 more are
  waiting.

Long examples on this page are split into several lines.

All messages are also described in a JSON Schema,
[`sdk/protocol.schema.json`](https://github.com/nekorg/pawbar/blob/main/sdk/protocol.schema.json). The types
of both SDKs are generated from this file.

## Example

This is the [pomodoro timer](/docs/writing-a-plugin#with-an-sdk) without an SDK, for the same `plugin.yaml`:

```python
#!/usr/bin/env python3
import json, select

def send(**msg):
    print(json.dumps(msg), flush=True)

# without a buffer, because select ignores buffered lines
pawbar = open(0, "rb", buffering=0)
work = left = 0
running = False

while True:
    if select.select([pawbar], [], [], 1)[0]:
        line = pawbar.readline()
        if not line:
            break    # stdin was closed
        msg = json.loads(line)
        if msg["type"] == "init":
            work = left = int(msg["options"]["work"])
        elif msg.get("name") == "toggle":
            running = not running
        elif msg.get("name") == "menu":
            send(type="menu", open=msg["open"], items=[
                {"id": "25", "label": "25 minutes"},
                {"id": "50", "label": "50 minutes"}])
        elif msg["type"] == "menu_click":
            work = left = int(msg["id"]) * 60
    elif running and left:
        left -= 1
    send(type="render",
         data={"left": f"{left // 60:02}:{left % 60:02}"},
         states=["running"] if running else [])
```

[`plugin run`](/docs/plugin-testing) prints all messages in both directions, and reports mistakes in the
messages of the plugin.

## Messages from pawbar

### `init`

The first message, which is sent once:

```json
{"type":"init","protocol":1,"options":{"work":1500},
 "monitors":[{"name":"eDP-1","width":1440,"height":900,"scale":2,
              "cell_width":9.5,"cell_height":19}]}
```

- `protocol` is the version of the protocol, currently always `1`.
- `options` contains all options, including the ones with a default value. The table under
  [Options](/docs/plugin-yaml#options) shows how each type is sent.
- `monitors` is the list of [monitors](/docs/sdk-python#monitor) that display the plugin. All sizes are in
  logical pixels, and `cell_width` and `cell_height` are the size of one text cell of the bar.

### `options`

Sent when an option with `live: true` has changed. `options` contains all options, as in `init`:

```json
{"type":"options","options":{"work":3000}}
```

### `monitors`

Sent when a monitor is added, removed or changed. `monitors` is the complete list, as in `init`.

### `verb`

Sent when a mouse binding runs a verb of the plugin:

```json
{"type":"verb","name":"toggle","args":[],"button":"left",
 "monitor":"eDP-1"}
```

| Field | Content |
|---|---|
| `name` | name of the verb |
| `args` | list with the arguments in the binding |
| `button` | button of the binding, such as `left` or `scroll-up` |
| `monitor` | name of the monitor |
| `item` | `id` of the item under the pointer |
| `hover` | `true` if a [hover binding](/docs/mouse#menus-on-hover) ran the verb |
| `steps` | scrolled distance with fractions, for a verb with `smooth: true` |
| `open` | number of the menu, for a verb with `menu: true`. See [List menus](#list-menus) |

### `hover` and `mouse`

These are only sent if they are listed under `events` in `plugin.yaml`. Bindings and the `hover` state work
without them.

```json
{"type":"hover","monitor":"eDP-1","in":true}
{"type":"mouse","monitor":"eDP-1","kind":"press","button":"left",
 "x":12,"y":9}
```

| Field | Content |
|---|---|
| `monitor` | name of the monitor |
| `item` | `id` of the item under the pointer |
| `in` | only in `hover`. `true` when the pointer enters, `false` when it leaves |
| `kind` | only in `mouse`. `press`, `release`, `move` or `wheel` |
| `button` | only in `mouse`. The mouse button, such as `left` or `scroll-up` |
| `x`, `y` | only in `mouse`. Position in pixels from the top left of the module or item |

`mouse` is sent in addition to the bindings. A click runs its binding when the button is released, so `press`
and `release` are both sent before the `verb`.

### `wake`

Sent when the system resumes from suspend. It has no other fields.

The messages about menus are described under [List menus](#list-menus) and [Custom menus](#custom-menus).

## Messages from the plugin

### `render`

Sets what the module displays:

```json
{"type":"render","data":{"left":"24:59"},"states":["running"]}
```

| Field | Content |
|---|---|
| `data` | values of the placeholders, as text, numbers or booleans. A placeholder of the type `time` is the Unix time in seconds |
| `states` | list of the states that are on |
| `icon` | an [icon](#icons) before the text |
| `effects` | parameters of [effects](#effects) |
| `items` | list of [items](#items), in place of the fields above |
| `monitor` | name of a monitor, if only this one displays it |

- A `render` always describes the whole module, so nothing is kept from the previous one. A placeholder that
  is missing is empty and reported in the log. With the value `null`, it's empty without a report.
- `{"type":"render"}` without any other fields hides the module.
- A `render` without `monitor` applies to all monitors, and also replaces the earlier ones for a single
  monitor.
- Placeholders, states and effects that aren't declared in `plugin.yaml` are reported in the log and ignored.
- When messages arrive faster than the bar is drawn, only the newest one is displayed.

### Items

With `items: true` in `plugin.yaml`, `render` contains a list of items. Each one has its own `data`,
`states`, `icon` and `effects`:

```json
{"type":"render","items":[
  {"id":"web","data":{"name":"web"},"states":["active"]},
  {"id":"db","data":{"name":"db"},"icon":{"name":"postgresql"}}]}
```

The `id` has to be unique. It's sent back as `item` in `verb`, `hover` and `mouse`.

### Icons

`icon` is an object with a `name` from the icon theme, the `path` of a file, or the content of a PNG file in
`png`, encoded in base64:

```json
{"type":"render","data":{"left":"24:59"},
 "icon":{"path":"icons/tomato.svg","cells":2}}
```

The fields are listed under [`Icon`](/docs/sdk-python#icon). An icon without `data` is displayed without any text.

### Effects

`effects` contains the parameters of each effect by its name:

```json
{"type":"render","data":{"level":40},
 "effects":{"meter":{"level":0.4}}}
```

The value depends on the type of the [parameter](/docs/writing-an-effect#params-types-and-attributes):

| Parameter | Value |
|---|---|
| one number, such as `float` | a number |
| vector, such as `float2` | a list of numbers |
| color | `#rrggbb`, `#rrggbbaa`, or a [theme color](/docs/styling#colors) such as `@accent` |
| `Bulk` | text in base64 |

The `[Set]` and `[Target]` fields of the effect's
[`State`](/docs/writing-an-effect#persistent-state-and-update) are set in the same way. A `[Set]` field is
only applied when its value changes. A `[Target]` field that is missing returns to its default.

### `trigger`

Starts an effect that runs once, such as [`ripple`](/docs/effects#ripple):

```json
{"type":"trigger","effect":"ripple"}
```

`set` contains parameters for this run. It also applies a `[Set]` field again if the value is the same as
before. In a module with items, `item` is required and contains the `id` of the item. An effect that doesn't
end by itself also has to be in the last `render`.

### `error`

Shows the [error chip](/docs/faq#error-chip) with the text in `text`, until the next `render`:

```json
{"type":"error","text":"server not reachable"}
```

## List menus

The `verb` for a menu contains a number in `open`, which has to be sent back in every message about this menu.
In this example, `>` is a message from pawbar, and `<` is a message from the plugin:

```
> {"type":"verb","name":"menu","args":[],"button":"left","open":7}
< {"type":"menu","open":7,"items":[
    {"id":"home","label":"Home"},
    {"id":"more","label":"More","submenu":true}]}
> {"type":"menu_load","open":7,"id":"more"}
< {"type":"submenu","open":7,"id":"more","items":[
    {"id":"work","label":"Work"}]}
> {"type":"menu_click","open":7,"id":"work"}
> {"type":"menu_closed","open":7}
```

| Message | From | Content |
|---|---|---|
| `menu` | plugin | opens the menu with the rows in `items`. When the menu is open, it replaces the rows |
| `menu_load` | pawbar | a submenu with `submenu: true` was opened, and `id` is the `id` of its row |
| `submenu` | plugin | rows of the submenu in `items`. It can also be sent later, to replace the rows |
| `menu_click` | pawbar | the row with this `id` was chosen |
| `menu_close` | plugin | closes the menu |
| `menu_closed` | pawbar | the menu was closed |

The fields of a row are listed under [`Row`](/docs/sdk-python#row), and have the same names in JSON. Every row
that can be chosen or loads its submenu requires an `id`.

- A menu can only be opened as the answer to a `verb`, within 5 seconds. If another menu verb was run on the
  same bar in the meantime, the menu isn't opened.
- `submenu` has to be sent within 2 seconds of `menu_load`. Until then, the menu doesn't react.
- `menu_closed` is also sent for a menu that was never displayed, because it was too late or because the click
  closed the menu that was already open.
- Submenus can be nested up to 8 levels deep.

## Custom menus

For a [custom menu](/docs/plugin-menus#custom-menus), the plugin sends `menu_draw` in place of `menu`, with the
size in cells from 1 to 1000. pawbar opens a kitty panel and sends the path of its terminal in `menu_tty`:

```
> {"type":"verb","name":"menu","args":[],"button":"left","open":8}
< {"type":"menu_draw","open":8,"width":40,"height":12}
> {"type":"menu_tty","open":8,"path":"/dev/pts/9",
    "width":44,"height":14,"px_width":792,"px_height":532,
    "keyboard":true,"theme":{...}}
< {"type":"menu_ready","open":8}
```

The plugin then opens this path, switches the terminal to raw mode and draws the first frame. The menu is
hidden until the plugin sends `menu_ready`.

| Message | From | Content |
|---|---|---|
| `menu_draw` | plugin | opens the menu with `width` and `height`. When the menu is open, it changes the size |
| `menu_tty` | pawbar | the terminal, with the fields below |
| `menu_ready` | plugin | the first frame is drawn |
| `ping` | pawbar | sent every second while the menu is open |
| `pong` | plugin | answer to `ping` |
| `menu_pointer` | plugin | the pointer has entered (`"in":true`) or left (`"in":false`) the menu |
| `menu_focus` | plugin | the terminal has received or lost the keyboard focus, also with `in` |
| `menu_close` | plugin | closes the menu |
| `menu_closed` | pawbar | the menu was closed |

`ping` and `pong` don't contain `open`.

### `menu_tty`

| Field | Content |
|---|---|
| `path` | path of the terminal |
| `width`, `height` | size in cells, including the padding from the menu theme |
| `px_width`, `px_height` | size in pixels |
| `keyboard` | whether the menu has the keyboard. A menu that was opened by hovering only has it after a click |
| `theme` | [menu theme](/docs/mouse#menu-theme) of the config, with the fields of [`Theme`](/docs/sdk-python#theme) |

This is an example for `theme`. `padding` is in cells, in the order top, right, bottom, left:

```json
{"fg":"#d8dee9","bg":"#1c1f26","hover":{"bg":"#2b303b"},
 "pressed":{},"disabled":{},"padding":[1,2,1,2],
 "colors":{"accent":"#88c0d0"}}
```

`menu_tty` is sent again with the same `path` when the size, the theme or `keyboard` has changed. The plugin
doesn't receive `SIGWINCH` for a new size, because the terminal isn't its controlling terminal. The SDKs send
this signal to their own process for TUI libraries.

### Requirements

The input in the terminal is only sent to the plugin, so the plugin has to handle these things:

- <kbd>Esc</kbd> is sent to the terminal like any other key. The plugin should then send `menu_close`.
- After `menu_closed`, the plugin has to close the terminal and stop drawing. A click on the module while the
  menu is open runs the verb again with a new `open`, and this number has its own `menu_closed`. The plugin
  therefore has to compare the number before it closes the terminal.
- A menu that was opened by hovering is closed when the pointer leaves it. This requires `menu_pointer` and
  `menu_focus`. The terminal reports the focus in mode `1004`, and the pointer in the modes `1003` and `1016`.
  When the pointer leaves the menu, kitty sends a mouse event with bit 256 set in the button.

The plugin has to answer within these limits:

| Missing answer | Result |
|---|---|
| no `menu_ready` within 2 seconds of `menu_tty` | the menu is closed |
| no `pong` for 3 seconds | the plugin is killed and started again |
| the terminal doesn't react for 1 second, for example because of too many images | the plugin is killed and started again |
