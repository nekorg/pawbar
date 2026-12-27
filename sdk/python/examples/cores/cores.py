#!/usr/bin/env python3
"""How busy the cpu is, with a menu drawn by hand."""

import collections
import os
import re
import select

import pawbar

W, H = 60, 8  # the graph, in cells
bar = pawbar.Bar()
hist = collections.deque([0.0] * W, W)
cores = []
last = None


def sample():
    global last, cores
    with open("/proc/stat") as f:
        now = [[int(n) for n in line.split()[1:9]] for line in f if line.startswith("cpu")]
    if last:
        busy = []
        for a, b in zip(last, now):
            d = [y - x for x, y in zip(a, b)]
            busy.append(1 - (d[3] + d[4]) / max(sum(d), 1))
        hist.append(busy[0])
        cores = busy[1:]
    last = now


bar.init(sample)
bar.every(1)(sample)


@bar.render
def render():
    return {"pct": round(hist[-1] * 100)}


@bar.verb
def graph(v):
    v.draw(W, H + 2 + ((os.cpu_count() or 1) + 3) // 4, paint)


def paint(canvas):
    canvas.raw()
    os.write(1, b"\x1b[?1004h\x1b[?1003h\x1b[?1016h")  # tell us about focus and the pointer
    inside = None
    while True:
        draw(canvas)
        canvas.ready()
        if not select.select([0], [], [], 1)[0]:
            continue
        for k in re.findall(rb"\x1b\[<\d+|\x1b\[[IO]|\x1b\[[\d;]*[A-Za-z~]|\x1b|[^\x1b]", os.read(0, 4096)):
            if k in (b"\x1b", b"q"):
                return
            if k in (b"\x1b[I", b"\x1b[O"):
                canvas.focus(k == b"\x1b[I")
            elif k.startswith(b"\x1b[<"):
                now = not int(k[3:]) & 256
                if now != inside:
                    inside = now
                    canvas.pointer(now)


def rgb(c, layer=38):
    return f"\x1b[{layer};2;{int(c[1:3], 16)};{int(c[3:5], 16)};{int(c[5:7], 16)}m"


def draw(canvas):
    t = canvas.theme
    top, _, _, left = t.padding
    fg, bg = t.fg or "#ffffff", t.bg or "#000000"
    hot, dim = t.colors.get("accent", fg), t.disabled.fg or fg
    out = []
    for r in range(H):  # eighths of a cell, from the bottom up
        up = (H - 1 - r) * 8
        out.append(rgb(hot) + "".join(" ▁▂▃▄▅▆▇█"[max(0, min(8, round(v * H * 8) - up))] for v in hist))
    out += [rgb(dim) + "a minute ago".ljust(W - 3) + "now", ""]
    for i in range(0, len(cores), 4):
        row = []
        for j, v in enumerate(cores[i : i + 4]):
            n = round(v * 10)
            row.append(f"{rgb(dim)}{i + j:2} {rgb(hot)}{'━' * n}{rgb(dim)}{'─' * (10 - n)}")
        out.append(" ".join(row))
    body = "".join(f"\x1b[{top + 1 + i};{left + 1}H{line}\x1b[K" for i, line in enumerate(out))
    print(f"\x1b[?2026h\x1b[?25l{rgb(bg, 48)}\x1b[2J{body}\x1b[?2026l", end="", flush=True)


bar.run()
