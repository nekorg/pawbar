#!/usr/bin/env python3
"""Uses everything there is. internal/plugin tests it, next to its go twin."""

import datetime
import os
import signal
import sys
import time

sys.path.insert(0, os.environ["PAWBAR_PY"])
import pawbar
from pawbar import Icon, Item, Render, Row

bar = pawbar.Bar()
last, n, listed = "", 0, None


def say(*words):
    global last
    last = " ".join(str(w).lower() if isinstance(w, bool) else str(w) for w in words)


@bar.init
def init():
    o = bar.options
    say("init", o["name"], o["tint"], o["share"], "[" + " ".join(o["list"]) + "]", len(bar.monitors))


@bar.options_changed
def options():
    say("options", round(bar.options["tick"] * 1000))


@bar.monitors_changed
def monitors():
    say("monitors", len(bar.monitors), f"{bar.monitors[0].cell_width:g}")


@bar.wake
def wake():
    say("wake")


@bar.every("tick")
def tick():
    global n
    n += 1


@bar.hover
def hover(h):
    say("hover", h.item, h.in_)


@bar.mouse
def mouse(m):
    say("mouse", m.item, m.kind, m.button, m.x, m.y)


@bar.picked
def picked(id):
    say("picked", id)


@bar.load
def load(id):
    return [Row("deep", "from " + id)]


@bar.stop
def stop():
    time.sleep(0.1)
    open("stopped", "w").close()


def rows(first):
    return [
        Row("one", first, toggle="radio", checked=True, icon=Icon("firefox")),
        Row(separator=True),
        Row(label="sub", submenu=[Row("in", "inside", keep_open=True)]),
        Row("more", "later", submenu=True),
        Row(label="off", disabled=True, glyph="x"),
    ]


@bar.verb
def menu(v):
    global listed
    listed = v.menu(rows("first"))


@bar.verb
def update(v):
    listed.update(rows("second"))


@bar.verb
def shut(v):
    listed.close()


@bar.verb
def gone(v):
    say("gone", listed.closed)


@bar.verb("args")
def arguments(v):
    say("args", "+".join(v.args), v.button, v.item or "", bool(v.hover), f"{v.steps or 0:g}")


@bar.verb
def fire(v):
    bar.trigger("meter", "a", {"level": 1})


@bar.verb
def fail(v):
    bar.error("broken <on> purpose")


@bar.verb
def slow(v):
    def work():
        time.sleep(0.05)
        return "slow done"

    bar.background(work, say)


@bar.verb("print")
def prints(v):
    print("stray words")


@bar.verb
def crash(v):
    raise RuntimeError("no handler for this")


@bar.verb
def draw(v):
    v.draw(10, 4, paint)


def paint(c):
    signal.signal(signal.SIGWINCH, lambda *_: size(c))
    c.raw()
    try:
        size(c)
        c.ready()
        while True:
            k = sys.stdin.read(1)
            if k == "r":
                c.resize(20, 5)
            elif k == "p":
                c.pointer(True)
                c.focus(True)
            elif k in ("q", ""):
                return
    finally:
        bar.do(lambda: say("painted"))


def size(c):
    print(
        f"size {c.width}x{c.height} {c.px_width} {c.theme.colors['accent']} {c.theme.padding[3]} {str(c.keyboard).lower()}.",
        end="",
        flush=True,
    )


@bar.render
def render():
    return Render(
        items=[
            Item(
                "a",
                {"last": last, "n": n, "at": datetime.datetime.fromtimestamp(1500), "yes": True},
                states=["on"],
                icon=Icon("firefox", 3),
                effects={"meter": {"level": 0.5}},
            )
        ]
    )


bar.run()
