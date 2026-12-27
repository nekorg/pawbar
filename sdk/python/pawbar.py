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

    def menu(self, rows):
        """Opens a list menu and returns its Menu. Returning the rows from the
        function of the verb does the same. The verb needs menu: true in
        plugin.yaml. pawbar draws the menu and handles the keyboard."""
        m = Menu(self._bar, self.open)
        if not self._opens("menu"):
            m.closed = True
            return m
        self._bar._menus[self.open] = m
        m.update(rows)
        return m

    def draw(self, width, height, paint):
        """Opens a menu of width by height cells that paint draws. The padding
        of the user's theme comes on top, and the verb needs menu: true in
        plugin.yaml.

        This returns at once. paint(canvas) runs in the main thread when the
        terminal is there, with stdin and stdout being that terminal, so any
        library works. Returning from it closes the menu. If the menu closes
        first, SystemExit is raised in it.

        The menu is not shown before canvas.ready()."""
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
    """Verb says a binding ran."""

    name: str  # as in plugin.yaml
    args: List[str]  # what the binding passes on
    button: Optional[str] = None  # left, scroll-up and so on
    monitor: Optional[str] = None
    item: Optional[str] = None  # the id of the item it was on
    hover: Optional[bool] = None  # the pointer resting ran it, not a click
    steps: Optional[float] = None  # how far a smooth verb scrolled
    open: Optional[int] = None  # identifies the menu, for verbs that open one


@dataclass
class Hover:
    """Hover says the pointer came or went. Needs hover under events in
    plugin.yaml."""

    in_: bool
    monitor: Optional[str] = None
    item: Optional[str] = None


@dataclass
class Mouse:
    """Mouse is any mouse event, on top of the bindings. Needs mouse under events
    in plugin.yaml."""

    kind: Literal["press", "release", "move", "wheel"]
    x: int  # pixels from the item's left
    y: int  # pixels from the item's top
    monitor: Optional[str] = None
    item: Optional[str] = None
    button: Optional[str] = None


@dataclass
class Render:
    """Render is everything the module shows, it replaces the one before. An empty
    one hides the module."""

    data: Optional[Data] = None  # fills the placeholders
    states: Optional[List[str]] = None  # the ones that are on
    items: Optional[List[Item]] = None  # instead of all the others, needs items: true in plugin.yaml
    icon: Optional[Icon] = None
    effects: Optional[Effects] = None
    monitor: Optional[str] = None  # only this one gets it, all do without


@dataclass
class Trigger:
    """Trigger fires an effect once."""

    effect: str  # one listed in plugin.yaml
    item: Optional[str] = None  # the id of its item
    set: Optional[Data] = None  # values for this run


@dataclass
class Monitor:
    """Monitor is a screen showing this plugin."""

    name: str
    width: int
    height: int
    scale: float
    cell_width: Optional[float] = None  # size of a text cell in pixels
    cell_height: Optional[float] = None


@dataclass
class Theme:
    """Theme is theme.menus of the config."""

    hover: Colors
    pressed: Colors
    disabled: Colors
    padding: List[int]  # cells to leave free: top, right, bottom, left
    colors: Dict[str, str]  # the named ones, like accent
    fg: Optional[str] = None
    bg: Optional[str] = None


@dataclass
class Colors:
    """Colors is a text and a background color, as #rrggbb. Either can be missing."""

    fg: Optional[str] = None
    bg: Optional[str] = None


# Data holds values by name. A time is unix seconds.
Data = dict


# Effects holds the values of effects by the name of the effect.
Effects = dict


@dataclass
class Item:
    """Item is one of several things a module shows."""

    id: str  # comes back with clicks on it
    data: Optional[Data] = None
    states: Optional[List[str]] = None
    icon: Optional[Icon] = None  # goes before the text, or alone without data
    effects: Optional[Effects] = None


@dataclass
class Icon:
    """Icon is a picture: a name, a path or a png."""

    name: Optional[str] = None  # from the icon theme
    cells: Optional[int] = None  # how wide, 2 if left out
    path: Optional[str] = None  # from the plugin's folder
    png: Optional[bytes] = None  # the file itself


@dataclass
class Row:
    """Row is a line of a list menu."""

    id: Optional[str] = None  # comes back when it is chosen
    label: Optional[str] = None
    toggle: Optional[Literal["check", "radio"]] = None
    checked: Optional[bool] = None
    disabled: Optional[bool] = None
    separator: Optional[bool] = None  # a line, with nothing else
    submenu: Optional[Union[bool, List[Row]]] = None  # rows, or true to load them later
    glyph: Optional[str] = None  # text before the label
    icon: Optional[Icon] = None
    keep_open: Optional[bool] = None  # choosing it does not close the menu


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
    """The plugin's side of pawbar."""

    def __init__(self):
        #: the options as they are now: durations in seconds, colors as #rrggbb
        self.options = {}
        #: the monitors showing the plugin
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

    def init(self, fn):
        """Runs fn() first, once the options are known."""
        return self._set("init", fn)

    def verb(self, fn):
        """Runs fn(verb) when a binding asks for the verb of that name, _ also
        standing for -. Use @bar.verb("name") for another name. If fn returns
        rows, they open as a list menu."""
        if isinstance(fn, str):
            return lambda f: self._set_verb(fn, f)
        return self._set_verb(fn.__name__, fn)

    def every(self, seconds):
        """Runs fn() every so many seconds, the first time that long after
        init. With the name of a duration option it takes the time from there,
        and follows the option when that is live."""

        def mark(fn):
            self._timers.append(_Timer(self, seconds, fn))
            return fn

        return mark

    def render(self, fn):
        """Sets what the module shows: fn() returns a Render, or just a dict
        for the placeholders. It runs after every other function, and pawbar
        only hears about it when the answer changed. Render() hides the
        module."""
        self._on.pop("render_each", None)
        return self._set("render", fn)

    def render_each(self, fn):
        """Is render for modules that differ between monitors, as fn(monitor)."""
        self._on.pop("render", None)
        return self._set("render_each", fn)

    def picked(self, fn):
        """Runs fn(id) when a row of a list menu is chosen."""
        return self._set("picked", fn)

    def load(self, fn):
        """Runs fn(id) when a submenu opens whose rows are to be loaded, id
        being the row it belongs to, and shows the rows it returns. The menu
        waits, 2 seconds at most."""
        return self._set("load", fn)

    def hover(self, fn):
        """Runs fn(hover) when the pointer comes or goes. It needs hover under
        events in plugin.yaml."""
        return self._set("hover", fn)

    def mouse(self, fn):
        """Runs fn(mouse) on every mouse event. It needs mouse under events in
        plugin.yaml."""
        return self._set("mouse", fn)

    def options_changed(self, fn):
        """Runs fn() when a live option changed."""
        return self._set("options_changed", fn)

    def monitors_changed(self, fn):
        """Runs fn() when a monitor came, went or changed."""
        return self._set("monitors_changed", fn)

    def wake(self, fn):
        """Runs fn() when the machine resumed from suspend."""
        return self._set("wake", fn)

    def stop(self, fn):
        """Runs fn() before run returns. There are 2 seconds to clean up."""
        return self._set("stop", fn)

    def _set(self, what, fn):
        self._on[what] = fn
        return fn

    def _set_verb(self, name, fn):
        self._verbs[name.replace("_", "-")] = fn
        return fn

    # what the functions can use

    def trigger(self, effect, item=None, set=None):
        """Fires an effect, after the render that follows."""
        self._triggers.append(Trigger(effect, item=item, set=set))

    def error(self, text):
        """Shows the error chip in place of the module, until the next of the
        plugin's functions has run without calling this."""
        self._error = str(text) or "the plugin reported an error"

    def do(self, fn):
        """Runs fn() like the other functions, in its turn and with a render
        after it, and returns its answer. For threads that want at the plugin's
        variables."""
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

    def background(self, work, then=None):
        """Runs work() in a thread, and then(result) in its turn."""

        def run():
            result = work()
            if then:
                self.do(lambda: then(result))

        self._thread(run)

    def log(self, *words):
        """Writes to pawbar's log. print does too, except while a menu the
        plugin draws is open: it goes to that one then."""
        os.write(self._log, (" ".join(map(str, words)) + "\n").encode("utf-8", "replace"))

    def run(self):
        """Talks to pawbar until that has no more use for the plugin."""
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
    """A list menu that is or was open."""

    def __init__(self, bar, open):
        self._bar, self._open = bar, open
        #: whether it is gone
        self.closed = False

    def update(self, rows):
        """Replaces the rows."""
        if not self.closed:
            self._bar._send("menu", {"open": self._open, "items": list(rows)})

    def close(self):
        if not self.closed:
            self._bar._send("menu_close", {"open": self._open})


# how long a menu may draw before it is shown regardless
_READY_AFTER = 0.4


class Canvas:
    """A menu the plugin draws itself, in a terminal of its own. It is a real
    kitty, with images, the mouse and the keyboard protocol."""

    def __init__(self, bar, open, paint):
        self._bar, self._open, self._paint = bar, open, paint
        self._ready = self._inside = False
        self._once = threading.Lock()
        #: whether the menu is gone
        self.closed = False
        #: the terminal's device
        self.path = None
        #: its size in cells, padding included, and in pixels
        self.width = self.height = self.px_width = self.px_height = 0
        #: what menus look like in the user's config, and the padding to leave free
        self.theme: Theme = None
        #: whether keys come to this menu. One opened by hovering has to be
        #: clicked first
        self.keyboard = False

    def ready(self):
        """Shows the menu. Call it when the first frame is drawn. Without it
        the menu is shown after 0.4 seconds, drawn or not."""
        with self._once:
            if self._ready:
                return
            self._ready = True
        self._send("menu_ready")

    def resize(self, width, height):
        """Asks for another size, without the padding. When the size, the theme
        or the keyboard changed, the program gets a SIGWINCH."""
        self._send("menu_draw", width=width, height=height)

    def pointer(self, inside):
        """Says whether the pointer is over the menu. A menu opened by hovering
        closes when it leaves, but only if it is told. Terminals report that in
        mode 1016, as a button with 256 in it."""
        self._send("menu_pointer", **{"in": bool(inside)})

    def focus(self, inside):
        """Says whether the terminal has the keyboard, which it reports in mode
        1004."""
        self._send("menu_focus", **{"in": bool(inside)})

    def close(self):
        """Closes the menu, like returning from paint."""
        self._send("menu_close")

    def raw(self):
        """Turns off echo and line editing. Libraries do it themselves, so it
        is only for drawing by hand."""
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
