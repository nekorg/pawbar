---
prev:
  text: 'CLI'
  link: '/docs/cli'
next:
  text: 'Writing a module'
  link: '/docs/writing-a-module'
---
# faq

things that go wrong, and what to do about them. most of them are kitty,
your gpu driver, or a config typo, in roughly that order of fun.

first stop for anything: the log, at `~/.local/state/pawbar/pawbar.log`
(or `$XDG_STATE_HOME/pawbar/pawbar.log`). run with
`--log-level=debug` if it is not saying enough.

## a module shows `⚠name` instead of its content

that is an error chip. either the entry has a config issue, or the module
failed to start, usually because the daemon it talks to is not running
(upower, NetworkManager, bluez, pipewire). `pawbar config check` lists
config issues with line numbers; the log says why a module failed to
start. the rest of the bar keeps running either way.

## "pawbar is already running"

one pawbar covers every monitor, so a second one refuses to start instead
of stacking duplicate bars on every screen. if you want fewer bars, use
`bar.outputs`. if you want a different bar per monitor, use an
[`outputs:` section](/docs/configuration#per-output-overrides).

## a monitor has no bar

check `bar.outputs` against the names your compositor uses
(`hyprctl monitors`, `swaymsg -t get_outputs`, `wlr-randr`). a name that
does not match anything plugged in is not an error, it just waits, so a
typo there fails silently. `pawbar config check` at least tells you when
an `outputs:` section can never apply.

## effects do not show up

shader effects need three things:

- `bar.shaders: true`
- `slangc` on `PATH` (the `shader-slang` package), or `SLANGC` pointing at it
- kitty 0.49 or newer

when one is missing pawbar says so in the log, in a notification, and in
`pawbar config check`, then runs without effects. stateful effects
(`ripple`, `spring`, `fade`) also want kitty newer than 0.51.1; see
[persist support](/docs/effects#persist-support).

## my kitty.conf shaders are running on the bar

with `bar.shaders` off, kitty applies `custom_shaders` from your
`kitty.conf` to the bar and menus too, and kitty has no value that clears
that option. set `bar.kitty.config: none` so the bar ignores your
`kitty.conf`, or turn pawbar's shaders on, which replaces them.

## menus do not look like my terminal

they do by default, since the shared kitty reads your `kitty.conf`. if you
set `bar.kitty.config: none`, menus get kitty's built-in defaults instead,
which start faster and look like nothing you have ever configured. style
them with [`theme.menus`](/docs/configuration#theme-menus).

## menus do nothing on x11

menus are disabled on x11 and pawbar says so in its log at startup. kitty
can only open floating panels there when the window manager plays along:
i3, bspwm and xmonad refuse them outright, and xfwm4 stacks every menu at
the same spot. the bar, hover and scrolling still work, tooltips show
wherever the window manager allows floating panels, clicks that would open
a menu do nothing, and the fullscreen reveal strip is off.
pawbar goes by kitty's own pick of backend, so `linux_display_server x11`
in your `kitty.conf` counts too. follow
[#24](https://github.com/nekorg/pawbar/issues/24) for progress.

## kitty crashes when a menu opens

intel arrow lake gpu, mesa 26.3, a wlroots compositor (sway, river, ...)?
some menu sizes make the compositor reject ccs-compressed buffers and the
shared kitty dies with them. start pawbar with `INTEL_DEBUG=noccs` in its
environment:

```sh
INTEL_DEBUG=noccs pawbar
```

## the bar takes a couple of seconds to appear, every single start

with shaders on and kitty built from master, kitty can keep recompiling
its custom shader pipeline on every start even though nothing changed: a
stale timestamp in its shader cache convinces it the cache is out of date.
until kitty ships a fix, delete the cache once and let it rebuild:

```sh
rm -rf ~/.cache/kitty/shaders/c
```

switching back and forth between a release kitty and a master build also
wipes that cache each time, since the two ship different slang versions.
pick one. `pawbar shaders warmup` after an upgrade makes the next start
warm.

## external monitor brightness does nothing

ddc/ci needs `i2c-dev` loaded and access to `/dev/i2c-*`. the full setup,
and what to expect from nvidia's proprietary driver (nothing good), is in
the [`backlight` docs](/docs/modules#permissions).

## complex scripts look wrong in menus

the bar shapes devanagari, arabic, thai and friends itself; menus draw
through the terminal and look exactly as bad as they do in any terminal.
see [complex scripts](/docs/configuration#complex-scripts).

## something else

open an issue with the log, your config, and what you expected. "it's
broken" is not a bug report, it's a mood.
