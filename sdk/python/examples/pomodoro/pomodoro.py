#!/usr/bin/env python3
"""A work and rest timer."""

import pawbar
from pawbar import Render, Row

bar = pawbar.Bar()
work = left = 0
running = False


@bar.init
def init():
    global work, left
    work = left = bar.options["work"]


@bar.every(1)
def tick():
    global left
    if running and left > 0:
        left -= 1


@bar.verb
def toggle(v):
    global running
    running = not running


@bar.verb
def menu(v):
    return [
        Row("reset", "Start over"),
        Row("25", "25 minutes", toggle="radio", checked=work == 25 * 60),
        Row("50", "50 minutes", toggle="radio", checked=work == 50 * 60),
    ]


@bar.picked
def picked(id):
    global work, left
    if id != "reset":
        work = int(id) * 60
    left = work


@bar.render
def render():
    m, s = divmod(int(left), 60)
    return Render({"left": f"{m:02}:{s:02}"}, states=["running"] if running else [])


bar.run()
