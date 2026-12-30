# Troubleshooting

This page lists known problems and their solutions, sorted by where they appear.

## Log

Errors and warnings are printed to the terminal and written to `~/.local/state/pawbar/pawbar.log`,
or to `$XDG_STATE_HOME/pawbar/pawbar.log` if that variable is set. More details are logged with the
level `debug`:

```sh
pawbar --log-level=debug
```

Mistakes in the config are also listed by [`pawbar config check`](/docs/configuration#errors), with
their line and column. It works while the bar is running.

## Bar

### No bar appears {#no-bar}

The reason is in the terminal or the log:

| Message | Solution |
|---|---|
| `pawbar is already running (pid 1234)` | Stop the running pawbar first. Only one can run in a desktop session, because it already has a bar on every monitor |
| `executable file not found in $PATH` | kitty isn't installed, or isn't on the `PATH` that pawbar was started with. [`bar.kitty.command`](/docs/how-it-works#kitty-settings) can be set to its full path |
| `no monitors selected (bar.outputs: none)` | `bar.outputs` has to be `all` or contain a monitor |
| `strict mode, refusing to start` | The config has errors, and `bar.strict` or `--strict` is on. The errors are listed above this message |

A second pawbar isn't needed for a different bar on each monitor. The
[`outputs`](/docs/bar#per-output-overrides) section of the config changes the bar of a single monitor.

On GNOME with Wayland, no bar can be shown, see [Compatibility](/docs/compatibility#wayland).

### A monitor has no bar {#a-monitor-has-no-bar}

If [`bar.outputs`](/docs/bar#monitors) is set, only the monitors in it have a bar. The names have to
match the ones from this command:

```sh
kitten panel --output-name=list
```

A name that doesn't match any connected monitor isn't reported as an error, because the monitor could
be connected later. A misspelled name therefore has no effect.

If the panel of a bar can't be opened 10 times in a row, the log contains `giving up after 10 failed
starts`, with the reason in the lines above. The next attempt is made when a monitor is connected or
the config is saved.

### The start is slow {#slow-start}

With [effects](/docs/effects) turned on, the shaders are compiled by pawbar and then by kitty. The
results are cached, so only the first start is slow. An update of kitty or `slangc` clears kitty's
cache, and so does switching between two versions of kitty, such as a release and a build from
source.

[`pawbar shaders warmup`](/docs/cli#shaders-warmup) fills the caches without starting the bar, for
example after an update. With `async: true` under
[`bar.shaders`](/docs/effects#enabling), the bar is shown right away, and the effects are added after
they're compiled.

### A change to the config has no effect {#config-no-effect}

The config is reloaded when it's saved, but some settings are only read at startup, such as
`bar.kitty`, `bar.font` and most of `bar.shaders`. [Hot reload](/docs/configuration#hot-reload) lists
all of them.

If the file isn't valid YAML, or if it has any error while `bar.strict` is on, the previous config
stays active, and the log contains `reload rejected`.

## Modules

### `⚠` and the name of a module {#error-chip}

![A bar with a red warning sign and the name clok in the middle](/shots/error-chip.png)

Either the entry has an error in the config, or the module couldn't be started. The rest of the bar
isn't affected. `pawbar config check` prints the errors in the config, and the log contains the reason
for a failed start. These modules can't start without a service or a device:

| Module | Requires |
|---|---|
| [`battery`](/docs/modules/battery) | a battery. On a desktop computer, the module can be removed |
| [`bluetooth`](/docs/modules/bluetooth) | bluez, and a Bluetooth adapter |
| [`powerprofiles`](/docs/modules/powerprofiles) | power-profiles-daemon or tuned-ppd |
| [`wifi`](/docs/modules/wifi) | NetworkManager, only on Linux |
| [`window`](/docs/modules/window), [`ws`](/docs/modules/ws) | Hyprland, sway or i3 |

A failed module is started again when the config is saved or pawbar is restarted. This also applies if
the service was only started after the bar.

For a [plugin](/docs/plugins), the sign can also mean that its program has exited. It's restarted
automatically, first after 1 second, and then with longer delays of up to 30 seconds. The error output
of the program is in the log.

### The brightness of a monitor doesn't change {#monitor-brightness}

External monitors are controlled over DDC/CI. This requires the kernel module `i2c-dev` and access to
`/dev/i2c-*`, see [Permissions](/docs/modules/backlight#external-monitors). DDC/CI also has to be
turned on in the menu of the monitor, and often doesn't work with the proprietary Nvidia driver.

## Menus

### Menus don't open on X11 {#menus-do-nothing-on-x11}

Menus are turned off on X11, and a click that would open one does nothing. kitty can't place floating
panels reliably there. i3, bspwm and xmonad don't support them, and Xfce places every menu at the same
position. [Fullscreen reveal](/docs/bar#fullscreen-reveal) isn't available either. The bar itself,
hover and scrolling work, and so do tooltips if the window manager supports floating panels.

The backend of kitty is what counts, so this also applies to a Wayland session with
`linux_display_server x11` in `kitty.conf`. [Compatibility](/docs/compatibility#x11) lists what works
on which window manager, and issue [#24](https://github.com/nekorg/pawbar/issues/24) is about X11
support.

### kitty crashes when a menu opens {#kitty-crashes-when-a-menu-opens}

All bars and menus close, and the bars are opened again after a moment. This is a bug in Mesa 26.3.0 to
26.3.2 on Intel GPUs such as Arrow Lake. The graphics buffers of some menu sizes are smaller than they
should be, and compositors such as sway, river, niri and KDE Plasma then close the connection to kitty.
Hyprland isn't affected.

The bug is
[fixed in Mesa 26.3.3](https://gitlab.freedesktop.org/mesa/mesa/-/commit/0d6029ef5d88c74a04dd537acdb095134402bbbf).
With an older version, turning off the compression of these buffers avoids the crash:

```sh
INTEL_DEBUG=noccs pawbar
```

### Menus have the wrong font or colors {#menu-look}

Menus use the font and colors from `kitty.conf`. With `bar.kitty.config: none`, that file isn't read,
and menus have kitty's default font and colors. [`theme.menus`](/docs/mouse#menu-theme) sets the colors
of menus separately from the terminal.

### Hindi or Arabic text is broken in menus {#menu-scripts}

On the bar, text in scripts such as Devanagari, Arabic or Thai is rendered by pawbar. Text in menus and
tooltips is rendered by kitty, where the characters can overlap or have gaps between them, the same as
in a terminal window. There is no setting for this. [Complex
scripts](/docs/how-it-works#complex-scripts) explains the reason.

## Effects

### Effects aren't shown {#no-effects}

Effects need `bar.shaders: true`, the compiler `slangc`, and kitty 0.49 or newer. If `slangc` or a
newer kitty is missing, the bar runs without effects. The reason is in the log, in a desktop
notification and in the output of `pawbar config check`:

```
shaders: slangc not found, install shader-slang (or set SLANGC). shader effects are off
```

If only `ripple`, `spring` and `fade` are missing, the version of kitty has no
[persist support](/docs/effects#persist-support). `pawbar version` shows which effects work with the
installed kitty.

An effect that was added to the config while the bar is running is only shown after a restart of
pawbar, unless [`compile_all`](/docs/effects#enabling) is on.

### Shaders from `kitty.conf` run on the bar {#kitty-conf-shaders}

While `bar.shaders` is off, `custom_shaders` from your `kitty.conf` also applies to the bar and its
menus. kitty has no value that turns this option off again, so it can't be removed with
`bar.kitty.overrides`. There are two solutions:

- `bar.shaders: true` replaces the shaders from `kitty.conf` with the effects of pawbar.
- `bar.kitty.config: none` ignores `kitty.conf` completely, including its font and colors. A path to
  another file without `custom_shaders` works too.

## Reporting a bug

Other problems can be reported as an [issue on GitHub](https://github.com/nekorg/pawbar/issues). A
report should include:

- the output of `pawbar version`
- the log, with `--log-level=debug`
- the config
- the compositor
- what happened, and what should have happened instead

"It's broken" is not a bug report.
