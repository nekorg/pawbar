# Copyright (c) 2025 Nekorg All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in pawbar's LICENSE file.
#
# SPDX-License-Identifier: bsd
"""For writing pawbar plugins. Copy this file next to your program.

A plugin is a program next to a plugin.yaml, which names its options,
placeholders, states and verbs. The program marks functions for a Bar to call:

    import pawbar

    bar = pawbar.Bar()
    count = 0

    @bar.verb
    def add(v):
        global count
        count += 1

    @bar.render
    def render():
        return {"count": count}

    bar.run()

They run one at a time, and the module is rendered after each of them, so they
can share variables without locks. Anything slow belongs in bar.background.
An exception nobody catches ends the plugin, and pawbar starts it again.

What a plugin prints goes to pawbar's log.
"""

from __future__ import annotations

import base64
import datetime
import json
import os
import queue
import select
import signal
import sys
import termios
import threading
import time
import traceback
import tty
from dataclasses import dataclass, fields, is_dataclass
from typing import Callable, Dict, List, Literal, Optional, Union

__all__ = ["Bar", "Menu", "Canvas"]


class _Opens:
    """what a verb can do besides holding data"""

    _bar: Bar

    def menu(self, rows: List[Row]) -> Menu:
        """Opens a menu with these rows and returns it. The verb requires
        `menu: true` in `plugin.yaml`.

        Rows that are returned by the function of the verb are also opened as a
        menu."""
        m = Menu(self._bar, self.open)
        if not self._opens("menu"):
            m.closed = True
            return m
        self._bar._menus[self.open] = m
        m.update(rows)
        return m

    def draw(self, width: int, height: int, paint: Callable[[Canvas], None]) -> None:
        """Opens a custom menu. The size is in cells, without the padding of
        the menu theme. `paint` is called when the terminal is ready, and the
        menu is closed when it returns. `draw` itself returns immediately. The
        verb requires `menu: true` in `plugin.yaml`.

        `paint` runs in the main thread, with the terminal as stdin and stdout.
        `SystemExit` is raised in it if the menu is closed first."""
        if not self._opens("draw"):
            return
        c = Canvas(self._bar, self.open, paint)
        self._bar._drawn[self.open] = c
        c.resize(width, height)

    def _opens(self, what):
        if not self.open:
            self._bar.error(f"{what}: the verb {self.name!r} needs menu: true in plugin.yaml")
        return bool(self.open)


# generated from protocol.schema.json, do not edit


@dataclass
class Verb(_Opens):
    """Verb is passed to the function of a verb."""

    name: str  # name of the verb
    args: List[str]  # arguments in the binding, such as `wrap` for `next wrap`
    button: Optional[str] = None  # button of the binding, such as `left` or `scroll-up`
    monitor: Optional[str] = None  # name of the monitor
    item: Optional[str] = None  # `id` of the item under the pointer
    hover: Optional[bool] = None  # whether a hover binding ran the verb
    steps: Optional[float] = None  # scrolled distance for a verb with `smooth: true`, with fractions
    open: Optional[int] = None  # number of the menu for a verb with `menu: true`. The SDKs use it internally


@dataclass
class Hover:
    """Hover is passed to the function for `hover` events."""

    in_: bool  # `true` when the pointer enters, `false` when it leaves
    monitor: Optional[str] = None  # name of the monitor
    item: Optional[str] = None  # `id` of the item


@dataclass
class Mouse:
    """Mouse is passed to the function for `mouse` events."""

    kind: Literal["press", "release", "move", "wheel"]  # kind of the event
    x: int  # position in pixels from the left of the module or item
    y: int  # position in pixels from the top of the module or item
    monitor: Optional[str] = None  # name of the monitor
    item: Optional[str] = None  # `id` of the item under the pointer
    button: Optional[str] = None  # mouse button, such as `left` or `scroll-up`


@dataclass
class Render:
    """Render describes the whole module. Values from the previous one are not
    kept, and one without any fields hides the module."""

    data: Optional[Data] = None  # values of the placeholders
    states: Optional[List[str]] = None  # names of the states that are on
    items: Optional[List[Item]] = None  # items of the module, used in place of the other fields. They require `items: true` in `plugin.yaml`
    icon: Optional[Icon] = None  # icon before the text
    effects: Optional[Effects] = None  # parameters of effects
    monitor: Optional[str] = None  # name of a monitor, if only this one displays it


@dataclass
class Trigger:
    """Trigger starts an effect that runs once."""

    effect: str  # name of the effect, as listed in `plugin.yaml`
    item: Optional[str] = None  # `id` of the item that displays the effect
    set: Optional[Data] = None  # parameters for this run


@dataclass
class Monitor:
    """Monitor is a monitor with this plugin."""

    name: str  # name of the output, such as `DP-1`
    width: int  # width in logical pixels
    height: int  # height in logical pixels
    scale: float  # scale of the monitor
    cell_width: Optional[float] = None  # width of a cell of the bar in logical pixels
    cell_height: Optional[float] = None  # height of a cell of the bar in logical pixels


@dataclass
class Theme:
    """Theme contains the menu theme of the config. Colors have the form
    `#rrggbb`."""

    hover: Colors  # colors of the row under the pointer
    pressed: Colors  # colors of a pressed row
    disabled: Colors  # colors of a disabled row
    padding: List[int]  # padding in cells, in the order top, right, bottom, left
    colors: Dict[str, str]  # theme variables by name
    fg: Optional[str] = None  # text color
    bg: Optional[str] = None  # background color


@dataclass
class Colors:
    """Colors contains a text and a background color in the form `#rrggbb`."""

    fg: Optional[str] = None  # text color
    bg: Optional[str] = None  # background color


# Data contains values by name. A time is a number of seconds since 1970.
Data = dict


# Effects contains the parameters of effects by the name of the effect.
Effects = dict


@dataclass
class Item:
    """Item is one item of a module that is a list of items."""

    id: str  # unique name of the item
    data: Optional[Data] = None  # values of the placeholders
    states: Optional[List[str]] = None  # names of the states that are on
    icon: Optional[Icon] = None  # icon before the text. Without `data`, only the icon is displayed
    effects: Optional[Effects] = None  # parameters of effects


@dataclass
class Icon:
    """Icon is an icon with either a `name`, a `path` or a `png`."""

    name: Optional[str] = None  # name of an icon in the icon theme
    cells: Optional[int] = None  # width in cells from 1 to 64, by default 2
    path: Optional[str] = None  # path of an SVG or PNG file, relative to the folder of the plugin
    png: Optional[bytes] = None  # content of a PNG file


@dataclass
class Row:
    """Row is a row of a menu."""

    id: Optional[str] = None  # text that identifies the row when it is chosen
    label: Optional[str] = None  # text of the row
    toggle: Optional[Literal["check", "radio"]] = None  # displays a check mark or a radio button
    checked: Optional[bool] = None  # whether the check mark or radio button is on
    disabled: Optional[bool] = None  # whether the row can't be chosen
    separator: Optional[bool] = None  # displays a line, without any other fields
    submenu: Optional[Union[bool, List[Row]]] = None  # rows of the submenu, or `true` to load them when the submenu is opened
    glyph: Optional[str] = None  # character before the text
    icon: Optional[Icon] = None  # icon before the text
    keep_open: Optional[bool] = None  # whether the menu stays open when the row is chosen


# end of generated
__all__ += [
    "Verb", "Hover", "Mouse", "Monitor", "Render", "Item", "Icon",
    "Effects", "Data", "Trigger", "Row", "Theme", "Colors",
]  # fmt: skip


def _read(cls, msg):
    """makes a cls of a message, without what it doesn't know"""
    return cls(**{f.name: msg[k] for f in fields(cls) for k in [f.name.rstrip("_")] if k in msg})


def _theme(msg):
    t = _read(Theme, msg)
    for part in ("hover", "pressed", "disabled"):
        setattr(t, part, _read(Colors, msg.get(part, {})))
    return t


def _plain(v):
    """turns a type of ours into what json can write"""
    if is_dataclass(v):
        return {f.name.rstrip("_"): x for f in fields(v) for x in [getattr(v, f.name)] if x is not None}
    if isinstance(v, (bytes, bytearray)):
        return base64.b64encode(v).decode()
    if isinstance(v, datetime.datetime):
        return v.timestamp()
    if isinstance(v, (set, frozenset, tuple)) or hasattr(v, "__iter__"):
        return list(v)
    raise TypeError(f"pawbar can't be sent a {type(v).__name__}: {v!r}")


def _message(kind, msg):
    if is_dataclass(msg):
        msg = _plain(msg)
    line = json.dumps({"type": kind, **msg}, default=_plain, ensure_ascii=False, separators=(",", ":"))
    return line.encode("utf-8", "replace") + b"\n"


class Bar:
    """A plugin creates one bar, registers its functions, and then calls `run`."""

    def __init__(self):
        #: current options by name, including the defaults. A duration is a
        #: number of seconds, and a color is text in the form `#rrggbb`
        self.options: dict = {}
        #: list of `Monitor`, the monitors with this plugin
        self.monitors: List[Monitor] = []
        self._on = {}
        self._verbs = {}
        self._timers = []
        self._queue = queue.SimpleQueue()
        self._paints = queue.SimpleQueue()
        self._over = threading.Event()
        self._lock = threading.Lock()
        self._worker = None
        self._menus = {}
        self._drawn = {}
        self._sent = {}
        self._error = self._error_sent = None
        self._triggers = []
        self._in, self._out, self._log = 0, 1, 2

    # what a program marks its functions with

    def init(self, fn: Callable[[], None]):
        """Called once at the start, when the options and monitors are known.
        """
        return self._set("init", fn)

    def verb(self, fn: Union[Callable[[Verb], Optional[List[Row]]], str]):
        """Called when a mouse binding runs the verb, which has to be listed
        under `verbs` in `plugin.yaml`. The error chip is shown if a listed
        verb has no function.

        The name of the function is the name of the verb, where `_` also stands
        for `-`. `@bar.verb("print")` sets a different name. Returned rows are
        opened as a menu."""
        if isinstance(fn, str):
            return lambda f: self._set_verb(fn, f)
        return self._set_verb(fn.__name__, fn)

    def every(self, seconds: Union[float, str]) -> Callable[[Callable[[], None]], object]:
        """Called in a fixed interval, for the first time after one interval. A
        call is skipped if the previous one hasn't run yet. The interval is a
        number of seconds or the name of a `duration` option. It changes with
        the option if that is live."""

        def mark(fn):
            self._timers.append(_Timer(self, seconds, fn))
            return fn

        return mark

    def render(self, fn: Callable[[], Union[Render, dict]]):
        """Called after every other function. Returns what the module displays.

        A dict with only the placeholders can be returned as well."""
        self._on.pop("render_each", None)
        return self._set("render", fn)

    def render_each(self, fn: Callable[[Monitor], Union[Render, dict]]):
        """Called once for each monitor, for different values on each monitor.
        Used in place of `render`."""
        self._on.pop("render", None)
        return self._set("render_each", fn)

    def picked(self, fn: Callable[[str], None]):
        """Called with the `id` of a menu row when the row is chosen."""
        return self._set("picked", fn)

    def load(self, fn: Callable[[str], List[Row]]):
        """Called with the `id` of a menu row when its submenu is opened, if
        `submenu` is `true`. Returns the rows of the submenu within 2 seconds.
        """
        return self._set("load", fn)

    def hover(self, fn: Callable[[Hover], None]):
        """Called when the pointer enters or leaves the module or an item.
        `hover` has to be listed under `events` in `plugin.yaml`."""
        return self._set("hover", fn)

    def mouse(self, fn: Callable[[Mouse], None]):
        """Called on every mouse event over the module. `mouse` has to be
        listed under `events` in `plugin.yaml`."""
        return self._set("mouse", fn)

    def options_changed(self, fn: Callable[[], None]):
        """Called when a live option was changed in the config or by a state.
        """
        return self._set("options_changed", fn)

    def monitors_changed(self, fn: Callable[[], None]):
        """Called when a monitor was connected, disconnected or changed."""
        return self._set("monitors_changed", fn)

    def wake(self, fn: Callable[[], None]):
        """Called after a suspend."""
        return self._set("wake", fn)

    def stop(self, fn: Callable[[], None]):
        """Called before the plugin exits. After 2 seconds, the process is
        killed."""
        return self._set("stop", fn)

    def _set(self, what, fn):
        self._on[what] = fn
        return fn

    def _set_verb(self, name, fn):
        self._verbs[name.replace("_", "-")] = fn
        return fn

    # what the functions can use

    def trigger(self, effect: str, item: Optional[str] = None, set: Optional[Data] = None) -> None:
        """Starts an effect that runs once, after the next render. The effect
        has to be listed under `effects` in `plugin.yaml`.

        `item` is the `id` of an item, and `set` contains parameters for this
        run."""
        self._triggers.append(Trigger(effect, item=item, set=set))

    def error(self, text: str) -> None:
        """Shows the error chip with this text, until the next function call
        without an error."""
        self._error = str(text) or "the plugin reported an error"

    def do(self, fn: Callable[[], object]) -> object:
        """Runs `fn` in turn with the other functions, waits for it, and
        renders the module. Threads have to use it to access the variables of
        the other functions.

        It returns the result of `fn`."""
        if threading.current_thread() is self._worker:
            return fn()
        done, answer = threading.Event(), []

        def turn():
            answer.append(fn())
            done.set()

        self._queue.put(turn)
        while not done.wait(0.1 if self._over.is_set() else 1):
            if self._over.is_set():
                return None
        return answer[0]

    def background(self, work: Callable[[], object], then: Optional[Callable[[object], None]] = None):
        """Runs `work` in a new thread, and then `then` with the result through
        `do`. An exception in `work` ends the plugin."""

        def run():
            result = work()
            if then:
                self.do(lambda: then(result))

        self._thread(run)

    def log(self, *words: object) -> None:
        """Writes to the log of pawbar. `print` does the same, except inside a
        custom menu, where it writes to the menu."""
        os.write(self._log, (" ".join(map(str, words)) + "\n").encode("utf-8", "replace"))

    def run(self) -> None:
        """Connects to pawbar and runs until the plugin is stopped.

        It has to be called in the main thread."""
        # prints of the plugin, and programs it starts, stay out of the messages
        self._in, self._out, self._log = os.dup(0), os.dup(1), os.dup(2)
        null = os.open(os.devnull, os.O_RDWR)
        os.dup2(null, 0)
        os.close(null)
        os.dup2(2, 1)
        if hasattr(sys.stdout, "reconfigure"):
            sys.stdout.reconfigure(line_buffering=True)
        self._painting = None
        signal.signal(signal.SIGUSR1, self._interrupt)
        # comes along with the end of stdin, stop needs the time
        signal.signal(signal.SIGTERM, lambda *_: self._end())
        self._worker = self._thread(self._work)
        self._thread(self._listen)
        while True:
            canvas = self._paints.get()
            if canvas is None:
                return
            self._painting = canvas
            canvas._run()
            self._painting = None

    # the machinery

    def _thread(self, fn):
        def run():
            try:
                fn()
            except BaseException:
                self._crash()

        t = threading.Thread(target=run, daemon=True)
        t.start()
        return t

    def _crash(self):
        os.write(self._log, traceback.format_exc().encode("utf-8", "replace"))
        os._exit(1)

    def _interrupt(self, *_):
        c = self._painting
        if c and c.closed and c._inside:
            raise SystemExit

    def _call(self, what, *args):
        if what in self._on:
            return self._on[what](*args)

    def _work(self):
        while not self._over.is_set():
            fn = self._queue.get()
            if self._over.is_set():
                break
            fn()
            self._show()
        for t in self._timers:
            t.set(0)
        self._call("stop")
        self._paints.put(None)

    def _listen(self):
        with os.fdopen(self._in, "rb") as f:
            for line in f:
                try:
                    msg = json.loads(line)
                    kind = msg["type"]
                except (ValueError, KeyError, TypeError):
                    self.log("from pawbar, not a message:", line)
                    continue
                self._hear(kind, msg)
        self._end()

    def _end(self):
        self._over.set()
        for c in list(self._drawn.values()):
            c._close()
        self._queue.put(None)

    def _hear(self, kind, msg):
        # what can't wait for its turn is answered here
        if kind == "ping":
            self._send("pong", {})
        elif kind == "menu_tty":
            c = self._drawn.get(msg["open"])
            if c:
                c._lent(msg)
        elif kind == "menu_closed":
            m = self._menus.pop(msg["open"], None)
            if m:
                m.closed = True
            c = self._drawn.pop(msg["open"], None)
            if c:
                c._close()
        elif kind in ("init", "options", "verb", "hover", "mouse", "monitors", "wake", "menu_click", "menu_load"):
            self._queue.put(lambda: self._handle(kind, msg))

    def _handle(self, kind, msg):
        if kind == "init":
            self.options = msg["options"]
            self.monitors = [_read(Monitor, m) for m in msg["monitors"]]
            self._call("init")
            for t in self._timers:
                t.follow()
        elif kind == "options":
            self.options = msg["options"]
            self._call("options_changed")
            for t in self._timers:
                t.follow()
        elif kind == "monitors":
            self.monitors = [_read(Monitor, m) for m in msg["monitors"]]
            self._call("monitors_changed")
        elif kind == "verb":
            v = _read(Verb, msg)
            v._bar = self
            fn = self._verbs.get(v.name.replace("_", "-"))
            if not fn:
                self.error(f"the program has no function for the verb {v.name!r}")
                return
            rows = fn(v)
            if rows is not None:
                v.menu(rows)
        elif kind == "hover":
            self._call("hover", _read(Hover, msg))
        elif kind == "mouse":
            self._call("mouse", _read(Mouse, msg))
        elif kind == "wake":
            self._call("wake")
        elif kind == "menu_click":
            self._call("picked", msg["id"])
        elif kind == "menu_load":
            rows = self._call("load", msg["id"])
            self._send("submenu", {"open": msg["open"], "id": msg["id"], "items": list(rows or [])})

    def _show(self):
        error, self._error = self._error, None
        triggers, self._triggers = self._triggers, []
        if error:
            if error != self._error_sent:
                self._send("error", {"text": error})
                self._error_sent = error
                self._sent.clear()
            return
        if "render_each" in self._on:
            for m in self.monitors:
                self._render(self._on["render_each"](m), m.name)
        elif "render" in self._on:
            self._render(self._on["render"](), None)
        self._error_sent = None
        for t in triggers:
            self._send("trigger", t)

    def _render(self, r, monitor):
        if isinstance(r, dict):
            r = Render(r)
        if not isinstance(r, Render):
            raise TypeError(f"render returned {r!r}, it takes a Render or a dict. Render() hides the module")
        r = _plain(r)
        if monitor:
            r["monitor"] = monitor
        line = _message("render", r)
        if self._sent.get(monitor) != line:
            self._sent[monitor] = line
            self._write(line)

    def _send(self, kind, msg):
        self._write(_message(kind, msg))

    def _write(self, line):
        with self._lock:
            try:
                while line:
                    line = line[os.write(self._out, line) :]
            except BrokenPipeError:
                pass  # stdin ends too


class _Timer:
    def __init__(self, bar, every, fn):
        self.bar, self.every, self.fn = bar, every, fn
        self.now, self.quit, self.waiting = 0, None, False

    def follow(self):
        self.set(self.bar.options.get(self.every, 0) if isinstance(self.every, str) else self.every)

    def set(self, seconds):
        if seconds == self.now:
            return
        if self.quit:
            self.quit.set()
            self.quit = None
        self.now = seconds
        if seconds > 0:
            self.quit = threading.Event()
            self.bar._thread(lambda quit=self.quit: self._tick(quit, seconds))

    def _tick(self, quit, seconds):
        due = time.monotonic() + seconds
        while not quit.wait(max(0, due - time.monotonic())):
            due = max(due + seconds, time.monotonic())
            # a slow plugin skips a beat, it doesn't fall behind
            if not self.waiting:
                self.waiting = True
                self.bar._queue.put(self._turn)

    def _turn(self):
        self.waiting = False
        self.fn()


class Menu:
    """A menu that was opened with `menu`."""

    def __init__(self, bar, open):
        self._bar, self._open = bar, open
        #: whether the menu was closed
        self.closed: bool = False

    def update(self, rows: List[Row]) -> None:
        """Replaces the rows. Has no effect on a closed menu."""
        if not self.closed:
            self._bar._send("menu", {"open": self._open, "items": list(rows)})

    def close(self) -> None:
        """Closes the menu."""
        if not self.closed:
            self._bar._send("menu_close", {"open": self._open})


# how long a menu may draw before it is shown regardless
_READY_AFTER = 0.4


class Canvas:
    """The terminal of a custom menu that was opened with `draw`."""

    def __init__(self, bar, open, paint):
        self._bar, self._open, self._paint = bar, open, paint
        self._ready = self._inside = False
        self._once = threading.Lock()
        #: whether the menu was closed
        self.closed: bool = False
        #: path of the terminal device
        self.path: Optional[str] = None
        #: width of the terminal in cells, with the padding
        self.width: int = 0
        #: height of the terminal in cells, with the padding
        self.height: int = 0
        #: width of the terminal in pixels
        self.px_width: int = 0
        #: height of the terminal in pixels
        self.px_height: int = 0
        #: `Theme` of the menus in the config, with the padding that has to be
        #: left empty
        self.theme: Theme = None
        #: whether the menu has the keyboard. A menu that was opened by
        #: hovering only has it after a click
        self.keyboard: bool = False

    def ready(self) -> None:
        """Shows the menu, after the first frame was drawn. Without this call,
        it's shown after 0.4 seconds."""
        with self._once:
            if self._ready:
                return
            self._ready = True
        self._send("menu_ready")

    def resize(self, width: int, height: int) -> None:
        """Changes the size in cells, without the padding."""
        self._send("menu_draw", width=width, height=height)

    def pointer(self, inside: bool) -> None:
        """Reports whether the pointer is over the menu. A menu that was opened
        by hovering is closed when the pointer leaves. In mouse mode 1016,
        kitty then sends an event with bit 256 set in the button."""
        self._send("menu_pointer", **{"in": bool(inside)})

    def focus(self, inside: bool) -> None:
        """Reports whether the terminal has the keyboard focus, which kitty
        sends in mode 1004."""
        self._send("menu_focus", **{"in": bool(inside)})

    def close(self) -> None:
        """Closes the menu, like returning from `paint`."""
        self._send("menu_close")

    def raw(self) -> None:
        """Turns off echo and line editing. TUI libraries do this themselves.
        """
        tty.setraw(0, termios.TCSANOW)

    def _send(self, kind, **msg):
        if not self.closed:
            self._bar._send(kind, {"open": self._open, **msg})

    def _lent(self, msg):
        first = self.path is None
        self.path, self.theme, self.keyboard = msg["path"], _theme(msg["theme"]), msg["keyboard"]
        self.width, self.height = msg["width"], msg["height"]
        self.px_width, self.px_height = msg["px_width"], msg["px_height"]
        if first:
            self._bar._paints.put(self)
        else:
            # libraries wait for this one, and the kernel doesn't send it
            os.kill(os.getpid(), signal.SIGWINCH)

    def _close(self):
        self.closed = True

        def nag():
            # a library can swallow the first one
            while self._bar._painting is self:
                os.kill(os.getpid(), signal.SIGUSR1)
                time.sleep(0.5)

        threading.Thread(target=nag, daemon=True).start()

    def _gone(self):
        # the terminal can go before pawbar says so
        p = select.poll()
        p.register(0, 0)
        return self.closed or bool(p.poll(0))

    def _run(self):
        if self.closed:
            return
        try:
            f = os.open(self.path, os.O_RDWR | os.O_NOCTTY)
        except OSError as e:
            self._bar.log("menu:", e)
            self.close()
            return
        saved = [os.dup(n) for n in (0, 1, 2)]
        names = ("stdin", "stdout", "stderr")
        files = [(getattr(sys, n), getattr(sys, "__" + n + "__")) for n in names]
        for n in (0, 1, 2):
            os.dup2(f, n)
        os.close(f)
        for n, name in enumerate(names):
            new = open(n, "w" if n else "r", encoding="utf-8", errors="replace", closefd=False)
            setattr(sys, name, new)
            setattr(sys, "__" + name + "__", new)
        late = threading.Timer(_READY_AFTER, self.ready)
        late.daemon = True
        late.start()
        try:
            self._inside = True
            self._paint(self)
        except BaseException as e:
            # with the terminal gone a library can fail in any way it likes
            if not isinstance(e, SystemExit) and not self._gone():
                self._bar._crash()
        finally:
            self._inside = False
        late.cancel()
        self.close()
        for n, name in enumerate(names):
            try:
                getattr(sys, name).flush()
            except (OSError, ValueError):
                pass
            setattr(sys, name, files[n][0])
            setattr(sys, "__" + name + "__", files[n][1])
        for n in (0, 1, 2):
            os.dup2(saved[n], n)
            os.close(saved[n])
