---
prev:
  text: 'Configuration'
  link: '/docs/configuration'
next:
  text: 'Effects'
  link: '/docs/effects'
---

# Module reference

Every module here ships with defaults that work, so `- battery` is a
complete entry and this page is for when you want more than "it works".

| module | shows |
|---|---|
| [`backlight`](#backlight) | screen brightness, internal panels and DDC/CI monitors |
| [`battery`](#battery) | battery level via upower |
| [`bluetooth`](#bluetooth) | adapter and device status via bluez |
| [`clock`](#clock) | date and time, plus a calendar menu |
| [`cpu`](#cpu) | cpu usage |
| [`custom`](#custom) | your own text, states and bindings |
| [`disk`](#disk) | filesystem usage |
| [`exec`](#exec) | output of a command |
| [`idleinhibitor`](#idleinhibitor) | keep the system awake |
| [`locale`](#locale) | current locale |
| [`mpris`](#mpris) | media player status |
| [`net`](#net) | network throughput |
| [`powerprofiles`](#powerprofiles) | power profile via power-profiles-daemon |
| [`ram`](#ram) | memory usage |
| [`sessioncontrols`](#sessioncontrols) | lock, logout, shutdown menu |
| [`tray`](#tray) | status notifier tray, with menus |
| [`volume`](#volume) | default sink volume, plus a device picker |
| [`wifi`](#wifi) | wifi status via NetworkManager |
| [`window`](#window) | focused window title |
| [`ws`](#ws) | workspaces |

Not in the list? Somebody may have written a [plugin](/docs/plugins).

For punctuation between modules see [`join`](/docs/configuration#separators-and-gaps).

Every module also takes the common [block keys](/docs/configuration#blocks)
(`fg`, `bg`, `format`, `tooltip`, `effects`, ...), a `states:` mapping and
an `on:` mapping. Each section below lists what the module adds: options,
placeholders, condition states and verbs. `ws` drives the `spring`
[shader effect](/docs/effects); `volume` and `backlight` drive `meter`.

Each section opens with the module's **shipped defaults**: the yaml file
embedded in pawbar that forms the bottom layer of its cascade. It is real
config in exactly the syntax you write, and a bare module name behaves as
if you pasted it. Print it with `pawbar config defaults <name>`, override
any key in your entry, unbind a shipped `on:` binding with `~`, or drop the
whole layer with `defaults: false` (see
[Shipped defaults](/docs/configuration#shipped-defaults)).

## `backlight`

Screen brightness: sysfs and logind for internal panels, DDC/CI over I2C for
external monitors.

Shipped defaults:

```yaml
format: "{icon}{light}%"
icons: ["󰃞", "󰃟", "󰃝", "󰃠"]
backend: auto
monitor: self
step: 5
poll: 10s
on:
  scroll-up: brightness-up
  scroll-down: brightness-down
```

| Option | Default | Description |
|---|---|---|
| `icons` | `["󰃞", "󰃟", "󰃝", "󰃠"]` | icon ramp, picked by brightness level |
| `backend` | `auto` | `auto`, `sysfs` or `ddc` |
| `monitor` | `self` | which output to control: `self` (the one this bar is on) or a connector name like `DP-1` |
| `step` | `5` | percentage step for `brightness-up`/`brightness-down` |
| `poll` | `10s` | how often to re-read a DDC monitor; `0s` disables it |

| Placeholder | Description |
|---|---|
| `{icon}` | brightness level icon |
| `{light}` | brightness percentage |
| `{now}` | raw brightness value |
| `{max}` | raw maximum brightness |
| `{backend}` | resolved backend, `sysfs` or `ddc` |

| Verb | Effect |
|---|---|
| `brightness-up` | raise by `step` (shipped: `scroll-up`) |
| `brightness-down` | lower by `step` (shipped: `scroll-down`) |
| `set-brightness` | set to the percentage given as an argument, e.g. `{ middle: set-brightness 100 }` |

### Choosing a backend

`auto` decides per monitor, and gets it right on ordinary hardware without
any configuration:

1. If the kernel says a backlight device drives this bar's output, use it.
   Laptop panels take this path.
2. Otherwise, if the output is connected and reachable over DDC/CI, use that.
   External monitors take this path.
3. Otherwise fall back to whatever backlight device exists.

Step 1 comes first on purpose. A laptop panel usually exposes an I2C channel
too (its DisplayPort AUX line), and talking DDC/CI to it does nothing good,
so an attached backlight device always wins.

A monitor that is not answering DDC/CI yet does not settle the question. Many
displays say nothing for the first seconds after link-up, which is exactly when
a bar started from `exec-once` probes them, so `auto` shows the sysfs device in
the meantime and hands control back to DDC/CI as soon as the display replies.
The same retry brings back a monitor that was switched off or on another input:
it is re-probed on a backoff that settles at once a minute.

Set `backend` explicitly to skip the guessing: `sysfs` never touches I2C, and
`ddc` fails loudly rather than falling back. To vary it per monitor, put the
entry under a top-level `outputs:` section:

```yaml
outputs:
  DP-1:
    right: [{ backlight: { backend: ddc } }, clock]
```

`backend`, `monitor` and `poll` are settled when the module starts; overriding
them from a `states:` block has no effect. The rest are live.

A monitor changed with its own OSD buttons announces nothing, so `poll` is how
that gets noticed. Internal panels do emit udev events and ignore `poll`.

### Permissions

Internal panels need no setup. pawbar asks logind to write the brightness,
which any active session may do: no group, no udev rule, no polkit prompt.
On a system without logind it writes `/sys/class/backlight/*/brightness`
directly, which needs membership in `video`, and falls back to `brightnessctl`
if that is installed.

DDC/CI is the part that needs permissions, because it means reading and
writing `/dev/i2c-*`.

1. Load the kernel module:

   ```sh
   sudo modprobe i2c-dev
   echo i2c-dev | sudo tee /etc/modules-load.d/i2c-dev.conf
   ```

2. Grant access, either way:

   - **Easiest: install `ddcutil` (2.0 or newer).** Its udev rules tag
     display I2C devices with `uaccess`, so the logged-in user gets an ACL
     automatically, with no group to join and no logout. Check it took with
     `getfacl /dev/i2c-*`.
   - **Manual.** Create the group, join it, and add a rule:

     ```sh
     sudo groupadd -f i2c
     sudo usermod -aG i2c $USER
     echo 'KERNEL=="i2c-[0-9]*", GROUP="i2c", MODE="0660"' \
       | sudo tee /etc/udev/rules.d/45-pawbar-i2c.rules
     sudo udevadm control --reload && sudo udevadm trigger
     ```

     Then log out and back in, so your session picks up the new group.

3. Confirm your monitors answer: `ddcutil detect`.

**Optional: install `ddcutil-service`.** pawbar prefers it when it is
present. It is a resident D-Bus service, so pawbar never spawns a process to
change brightness, and it carries libddcutil's quirk handling for monitors
that bend the spec. It runs as your user, so it does not replace the
`/dev/i2c-*` access above. Without it pawbar speaks DDC/CI on the bus itself.

**Nvidia's proprietary driver** often fails at DDC/CI, and the I2C buses it
exposes are frequently not the DDC channels at all. If `ddcutil detect` finds
nothing, `auto` will quietly fall back to sysfs; `backend: sysfs` skips the
probe entirely.

## `battery`

Battery level via upower.

Shipped defaults:

```yaml
format: "{icon}{bat}%"
discharging_icons: ["󰂃", "󰁺", "󰁻", "󰁼", "󰁽", "󰁾", "󰁿", "󰂀", "󰂁", "󰂂", "󰁹"]
charging_icons: ["󰢟", "󰢜", "󰂆", "󰂇", "󰂈", "󰢝", "󰂉", "󰢞", "󰂊", "󰂋", "󰂅"]
charged_icon: "󱟢"
warn_at: 30
low_at: 15
states:
  warn: { fg: "@warning" }
  low: { fg: "@urgent" }
  hover: { format: "{hours} hrs {minutes} mins" }
```

| Option | Default | Description |
|---|---|---|
| `discharging_icons` | `["󰂃", "󰁺", ... "󰁹"]` | icon ramp while discharging |
| `charging_icons` | `["󰢟", "󰢜", ... "󰂅"]` | icon ramp while charging |
| `charged_icon` | `"󱟢"` | icon when fully charged |
| `warn_at` | `30` | percentage that turns on the `warn` state |
| `low_at` | `15` | percentage that turns on the `low` state |

| Placeholder | Description |
|---|---|
| `{icon}` | battery level icon |
| `{bat}` | battery percentage |
| `{hours}` | hours until full/empty |
| `{minutes}` | minutes until full/empty (0-59) |

| State | Shipped styling | When |
|---|---|---|
| `warn` | `fg: "@warning"` | at or below `warn_at` |
| `low` | `fg: "@urgent"` | at or below `low_at` |
| `charging` | none | plugged in and charging |
| `charged` | none | fully charged |
| `hover` | ETA format (see above) | pointer over the module |

## `bluetooth`

Adapter and device status via bluez.

Shipped defaults:

```yaml
format: "󰂱"
states:
  disconnected: { format: "" }
  off: { fg: darkgray, format: "󰂲" }
```

No options.

| Placeholder | Description |
|---|---|
| `{device}` | connected device name |

| State | Shipped styling | When |
|---|---|---|
| `disconnected` | empty format (hidden) | powered, nothing connected |
| `off` | `fg: darkgray`, format `󰂲` | adapter powered off |

Add a user state to show the device name on demand:

```yaml
- bluetooth:
    states:
      detail: { format: "󰂱 {device}" }
    on:
      left: { cycle: [detail] }
```

## `clock`

Wall-clock date and time.

Shipped defaults:

```yaml
format: "{time:%Y-%m-%d %H:%M:%S}"
tick: 5s
auto_tick: true
on:
  right: calendar
```

| Option | Default | Description |
|---|---|---|
| `auto_tick` | `true` | derive the tick from the displayed granularity: a format showing seconds ticks every second, one showing minutes ticks on the minute |
| `tick` | `5s` | fixed interval, used when `auto_tick` is off |

Ticks are aligned to wall-clock boundaries, so `%M` changes exactly on
the minute.

| Placeholder | Description |
|---|---|
| `{time}` | current time; the spec is a strftime layout, e.g. `{time:%H:%M}` |

| Verb | Effect |
|---|---|
| `calendar` | open the calendar menu at the pointer (shipped: `right`) |

## `cpu`

CPU usage percentage.

Shipped defaults:

```yaml
format: " {cpu}%"
tick: 3s
high_at: 90
high_for: 7s
states:
  high: { fg: "@urgent" }
```

| Option | Default | Description |
|---|---|---|
| `tick` | `3s` | sample interval |
| `high_at` | `90` | usage percentage that arms the `high` state |
| `high_for` | `7s` | how long usage must stay above `high_at` before `high` triggers |

| Placeholder | Description |
|---|---|
| `{cpu}` | usage percentage |

| State | Shipped styling | When |
|---|---|---|
| `high` | `fg: "@urgent"` | sustained load (see `high_at`/`high_for`) |

## `custom`

User-defined text. Combine `format`, states and `on:` for anything
interactive; there is no module-specific behavior.

Shipped defaults:

```yaml
format: ""
```

```yaml
- custom:
    format: "hello"
    states:
      alt: { format: "world" }
    on:
      left: { cycle: [alt] }
      right: { run: "pavucontrol" }
```

No options, placeholders, states or verbs of its own.

## `disk`

Filesystem usage for one mountpoint.

Shipped defaults:

```yaml
format: "{icon}{used_pct}%"
tick: 10s
path: /
icon: disk
unit: auto
use_si: false
warn_at: 80
critical_at: 90
states:
  warn: { fg: "@warning" }
  critical: { fg: "@urgent" }
```

| Option | Default | Description |
|---|---|---|
| `path` | `/` | mountpoint to report |
| `tick` | `10s` | refresh interval |
| `icon` | disk icon | icon used by `{icon}` |
| `unit` | `auto` | `auto` scales dynamically; or a fixed unit (`GB`, `GiB`, `MB`, ...) |
| `use_si` | `false` | decimal (SI) units instead of binary |
| `warn_at` | `80` | percentage that turns on `warn` |
| `critical_at` | `90` | percentage that turns on `critical` |

| Placeholder | Description |
|---|---|
| `{icon}` | module icon |
| `{used}` `{free}` `{total}` | space in the selected unit |
| `{used_pct}` `{free_pct}` | percentages |
| `{unit}` | selected unit name |

| State | Shipped styling | When |
|---|---|---|
| `warn` | `fg: "@warning"` | usage at or above `warn_at` |
| `critical` | `fg: "@urgent"` | usage at or above `critical_at` |

A handy detail toggle:

```yaml
- disk:
    states:
      detail: { format: "{icon} {used:.2f}/{total:.2f} {unit}" }
    on:
      left: { cycle: [detail] }
```

## `exec`

Shows what a command prints. It runs on an interval, once, or as one
long-lived process whose every line replaces the text.

Shipped defaults:

```yaml
format: "{output}"
tooltip: { format: "{tooltip}" }
tick: 5s
continuous: false
timeout: 10s
json: false
states:
  failed: { fg: "@urgent" }
  empty: { format: "" }
```

| Option | Default | Description |
|---|---|---|
| `command` | none, required | a string runs through `sh -c`, so pipes and `$()` work; a list (`[cat, /proc/loadavg]`) runs as is |
| `tick` | `5s` | rerun interval; `0` runs once, then only on `refresh` and after resume |
| `continuous` | `false` | keep one process running and show each line it prints |
| `timeout` | `10s` | kill a run that takes longer; `0` for none. Ignored by `continuous` |
| `json` | `false` | read each line as a JSON object |

Note that `on: run:` splits a string on spaces and uses no shell;
`command` does use one. Write a list when you don't want it.

With `json: false`, `{output}` is the last non-empty line of stdout (in
`continuous` mode, the latest line) and `{tooltip}` is empty. With
`json: true` every field of the object is a placeholder, `{output}` is its
`text`, and `text`, `alt`, `tooltip`, `class` and `percentage` default to
empty (or 0) so a format can name them whatever the line carries. That is
waybar's custom-module protocol, so its scripts work unchanged; restyle on
a `class` with a [data state](/docs/configuration#data-states):

```yaml
- exec:
    command: ~/.local/bin/updates.sh
    tick: 30m
    json: true
    states:
      many: { when: "class == 'many'", fg: "@warning" }
```

Runs never overlap: a tick that lands while the last run is still going is
skipped. Each run gets its own process group, and stop, reload, `refresh`
and `timeout` take the whole group down (SIGTERM, then SIGKILL two seconds
later), background children included. Stdout is read up to 64 KiB a run
(a line, in `continuous` mode); stderr goes to the log. A `continuous`
command that exits is restarted after 1s, doubling up to 30s while it
keeps dying young.

A `continuous` script must flush each line: `python -u`, `stdbuf -oL`, or
`fflush()` in awk. Otherwise its output sits in a buffer and the bar
shows nothing.

| Placeholder | Description |
|---|---|
| `{output}` | the line, or the JSON `text` |
| `{tooltip}` | the JSON `tooltip`; empty otherwise, which hides the tooltip |
| any JSON field | with `json: true` |

| State | Shipped styling | When |
|---|---|---|
| `failed` | `fg: "@urgent"` | the last run exited non-zero, timed out, or printed a line that isn't a JSON object |
| `empty` | `format: ""` (hidden) | the output is empty |

| Verb | Description |
|---|---|
| `refresh` | run now; restarts a `continuous` command |

```yaml
- exec:
    command: "uptime -p | sed 's/^up //'"
    tick: 1m
- exec:
    command: [cat, /proc/loadavg]
    format: "{sub(output, `^(\\S+ \\S+ \\S+).*`, '$1')}"
    on:
      left: refresh
- exec:
    command: "playerctl --follow metadata --format '{{ artist }} - {{ title }}'"
    continuous: true
```

## `idleinhibitor`

Keeps the system awake through the desktop portal.

Shipped defaults:

```yaml
format: "󰛐"
states:
  inhibiting: { format: "󰛑" }
on:
  left: toggle
```

No options or placeholders.

| State | Shipped styling | When |
|---|---|---|
| `inhibiting` | format `󰛑` | idle is currently inhibited |

| Verb | Effect |
|---|---|
| `toggle` | toggle idle inhibition (shipped: `left`) |

## `locale`

Current locale from the environment.

Shipped defaults:

```yaml
format: "{locale}"
tick: 7s
```

| Option | Default | Description |
|---|---|---|
| `tick` | `7s` | refresh interval |

| Placeholder | Description |
|---|---|
| `{locale}` | language-REGION, e.g. `en-US` |

## `mpris`

Media player status via MPRIS.

Shipped defaults:

```yaml
format: "󰫔"
web_covers: true
states:
  playing: { format: "{title~} • {artists~}" }
  paused: { format: "{title~} • {artists~}" }
cursor: pointer
on:
  left: play-pause
  middle: raise
  right: menu
```

| Option | Default | Description |
|---|---|---|
| `web_covers` | `true` | download covers given as web links; the host sees your address |

The bar sticks with one player until it stops playing, then moves to one
that is.

| Placeholder | Description |
|---|---|
| `{artists}` | track artists, comma separated |
| `{title}` | track title |

| State | Shipped styling | When |
|---|---|---|
| `playing` | play-icon format | a player is playing |
| `paused` | pause-icon format | a player is paused |

The base format (idle icon) shows when no player is active.

| Verb | Effect |
|---|---|
| `play-pause` | toggle playback on the active player (shipped: `left`) |
| `menu` | open the player menu at the pointer (shipped: `right`) |
| `raise` | bring the active player's window to the front, if it has one (shipped: `middle`) |

The menu controls every player, not just the one on the bar. Click the cover
or title to raise its window, scroll on the seek bar or volume to adjust them.

Drag the seek bar to scrub. It seeks when the pointer rests and when you let
go. Pull the pointer away from the bar, up or down, and the drag slows to a
half, a quarter, then a tenth, for landing on the exact second. Scrolling
moves one second a step.

A pinned player keeps the bar no matter what else is playing, and gets it
back whenever it returns, restarts included.

## `net`

Network throughput, read from rtnetlink: one request a tick for the
interface it watches, no `/proc` parsing. Route and link changes arrive
as netlink events, so switching from wifi to ethernet, or a cable coming
out, shows up at once rather than on the next tick.

Shipped defaults:

```yaml
format: "↓{down} ↑{up}"
tick: 1s
interface: auto
unit: auto
use_si: false
bits: false
smoothing: 0
states:
  disconnected: { format: "↓- ↑-", dim: true }
```

| Option | Default | Description |
|---|---|---|
| `interface` | `auto` | `auto`, `all`, a name (`wlan0`) or a glob (`wl*`, `en*`) |
| `tick` | `1s` | refresh interval |
| `unit` | `auto` | `auto` picks a unit per value; or a fixed one (`kB`, `MiB`, ...) |
| `use_si` | `false` | decimal (kB, MB) instead of binary (KiB, MiB) |
| `bits` | `false` | show bits (kb, Mb) instead of bytes |
| `smoothing` | `0` | weight given to the previous reading, from `0` (off) up to but not including `1` |

`auto` measures the interface the kernel would send internet traffic
through, policy routing included, the way `ip route get 1.1.1.1` answers
(nothing is sent). Under a VPN that is the tunnel. `all` sums every
interface that is up except loopback; it counts a packet twice when it
crosses a bridge or a container's veth, so a glob over the physical
links is usually what you want.

Rates divide by the time that actually passed between readings, so a late
tick doesn't spike. A counter that goes backwards (a driver reset, a
replugged adapter) reads as idle for one tick.

| Placeholder | Description |
|---|---|
| `{down}` `{up}` `{total}` | scaled rates with their unit, like `363kB`: one decimal below 10, none above |
| `{down_bps}` `{up_bps}` `{total_bps}` | raw rates in bytes per second, whatever `bits` says, for expressions and `when:` |
| `{interface}` | measured interfaces, comma separated |
| `{count}` | how many interfaces are measured |

| State | Shipped styling | When |
|---|---|---|
| `disconnected` | `format: "↓- ↑-"`, dim | no measured interface is up, or nothing routes out |

```yaml
- net:
    interface: "en*"
    use_si: true
    smoothing: 0.5
    states:
      busy: { when: "down_bps > 5e6", fg: "@warning" }
    tooltip: { format: "{interface}" }
```

## `powerprofiles`

Power profile via power-profiles-daemon.

Shipped defaults:

```yaml
format: "󰐦"
states:
  performance: { format: "󰓅" }
  balanced: { format: "󰾅" }
  power-saver: { format: "󰾆" }
on:
  left: toggle
  right: menu
```

No options.

| Placeholder | Description |
|---|---|
| `{profile}` | active profile name |

| State | Shipped styling | When |
|---|---|---|
| `performance` | format `󰓅` | that profile is active |
| `balanced` | format `󰾅` | |
| `power-saver` | format `󰾆` | |

| Verb | Effect |
|---|---|
| `toggle` | cycle performance, power-saver, balanced (shipped: `left`) |
| `menu` | open the profile menu at the pointer (shipped: `right`) |

## `ram`

Memory usage.

Shipped defaults:

```yaml
format: "{icon}{used_pct}%"
tick: 10s
icon: compass
unit: auto
use_si: false
warn_at: 80
critical_at: 90
states:
  warn: { fg: "@warning" }
  critical: { fg: "@urgent" }
```

Options, placeholders and states are identical to [`disk`](#disk),
minus `path` (and with its own default `icon`).

## `sessioncontrols`

Session menu launcher.

Shipped defaults:

```yaml
format: "󰐦"
on:
  right: menu
```

| Verb | Effect |
|---|---|
| `menu` | open the session menu: lock, logout, shutdown, ... (shipped: `right`) |

## `tray`

Status-notifier item tray.

Shipped defaults:

```yaml
cursor: pointer
gap: 1
fit: drawing
item: {padding: "2px"}
```

| Option | Default | Description |
|---|---|---|
| `fit` | `drawing` | fit the visible drawing, or the entire `canvas` including its transparent border |

No placeholders or verbs. Left click activates an item, middle click
secondary-activates it and right click opens its menu. Scroll at will.

**An icon gets at most one row.** [`item.padding`](/docs/configuration#item-gaps)
insets each drawing. The tray asks the icon theme for artwork at the
resulting size. An application supplying its own pixels has already
settled the matter.

Give two icons identical canvases and their authors are perfectly at
liberty to fill wildly different amounts of the damn things.
`fit: drawing` measures pixels with alpha above 16/255. A wide logo
gets up to three columns. pawbar remembers the smallest drawing seen
for that item and icon name, so a new badge can spill into spare room
without shrinking the logo. Anything beyond the slot gets clipped.
`fit: canvas` fits the lot into two columns, transparent acreage included.

## `volume`

Default-sink volume via pulseaudio/pipewire.

Tracks whatever the audio server currently calls the default sink, so
switching outputs elsewhere (`pavucontrol`, `pactl set-default-sink`) is
picked up straight away. The connection is re-established on its own if
the audio server restarts, and pawbar may be started before it is up.

Shipped defaults:

```yaml
format: "{icon}{vol}%"
icons: ["󰕿", "󰖀", "󰕾"]
step: 5
available_only: true
states:
  muted: { fg: darkgray, format: "󰖁MUTED" }
  disconnected: { fg: darkgray, format: "󰖁" }
on:
  left: toggle-mute
  right: sink-menu
  scroll-up: volume-up
  scroll-down: volume-down
```

| Option | Default | Description |
|---|---|---|
| `icons` | `["󰕿", "󰖀", "󰕾"]` | icon ramp, picked by volume |
| `step` | `5` | percentage step for `volume-up`/`volume-down` |
| `available_only` | `true` | hide devices with nothing plugged in from the sink menu |

| Placeholder | Description |
|---|---|
| `{icon}` | volume level icon |
| `{vol}` | volume percentage |
| `{sink}` | default sink name, e.g. `WH-1000XM4` |

| State | Shipped styling | When |
|---|---|---|
| `muted` | `fg: darkgray`, format `󰖁MUTED` | the default sink is muted |
| `disconnected` | `fg: darkgray`, format `󰖁` | no connection to the audio server |

| Verb | Effect |
|---|---|
| `toggle-mute` | mute/unmute (shipped: `left`) |
| `volume-up` | raise by `step` (shipped: `scroll-up`) |
| `volume-down` | lower by `step` (shipped: `scroll-down`) |
| `sink-menu` | open the output-device picker (shipped: `right`) |

The sink menu lists outputs with their current volume and a radio mark on
the active one, and follows the server while it is open: volumes move as
they change, devices appear and disappear as they are plugged in, and it
fills itself in if the audio server comes back while you are looking at
it. Picking one sets the default sink; whether already playing
streams follow is up to the audio server: pipewire-pulse moves them,
classic pulseaudio leaves them where they are.

Device names are shortened: pulseaudio reports a sink as its card name
with the profile glued on the end (`Core Ultra 200H/200V Series Processors
HD Audio HDMI / DisplayPort 1 Output`), and the menu shows what pipewire
calls the node instead: usually the monitor's own name, `Speaker`, or the
bluetooth device. Without pipewire the card prefix is stripped off the
description instead.

`available_only` hides outputs whose port reports nothing plugged into it,
which is what keeps unused HDMI/DisplayPort outputs off the list. Devices
with no jack detection at all (built-in speakers, USB DACs) and virtual
sinks report no such thing and are always shown, as is the current default
sink.

## `wifi`

Wifi status via NetworkManager.

Shipped defaults:

```yaml
format: "{icon}"
tick: 5s
device_index: 2
icons: ["󰤯", "󰤟", "󰤢", "󰤥", "󰤨"]
states:
  disconnected: { fg: darkgray, format: "󰤭" }
```

| Option | Default | Description |
|---|---|---|
| `tick` | `5s` | signal strength refresh interval |
| `device_index` | `2` | NetworkManager device number |
| `icons` | `["󰤯", ... "󰤨"]` | icon ramp, picked by strength |

| Placeholder | Description |
|---|---|
| `{icon}` | signal strength icon |
| `{ssid}` | connected network name |
| `{interface}` | wireless interface name |
| `{strength}` | signal strength percentage |

| State | Shipped styling | When |
|---|---|---|
| `disconnected` | `fg: darkgray`, format `󰤭` | no active access point |

A detail toggle plus interface on hover:

```yaml
- wifi:
    states:
      detail: { format: "{icon} {ssid}" }
      hover: { format: "{interface}" }
    on:
      left: { cycle: [detail] }
```

## `window`

The window on show (hyprland, i3/sway).

Shipped defaults:

```yaml
format: "[@black on @cool] {class} [/] {title~}"
monitor: self
states:
  empty: { format: "" }
```

| Option | Default | Description |
|---|---|---|
| `monitor` | `self` | which window to follow: `self` (the one this bar's monitor is showing) or `focused` (wherever focus is) |

| Placeholder | Description |
|---|---|
| `{title}` | window title |
| `{class}` | window class (app_id on sway) |
| `{initial_title}` | title the window opened with (hyprland; empty elsewhere) |
| `{initial_class}` | class the window opened with (hyprland; empty elsewhere) |
| `{workspace}` | name of the workspace it is on |
| `{pid}` | process id (hyprland, sway; 0 on i3) |
| `{xwayland}` | `true` for an x11 window under xwayland |

With `monitor: self` each bar names the window on its own screen, so the
title stays put when you move focus to the other monitor; `focused` makes
every bar mirror the focused window.

| State | Shipped styling | When |
|---|---|---|
| `empty` | `format: ""` | no window on show |
| `floating` | none | the window floats |
| `fullscreen` | none | the window is fullscreen (maximized doesn't count) |
| `pinned` | none | the window is pinned; sticky on i3/sway |
| `grouped` | none | the window is in a group; in a tabbed or stacked container on i3/sway |

Give `empty` a format to keep something on the bar over an empty
workspace, and cut long titles in the middle instead of the end:

```yaml
- window:
    format: "{class} [dim]{title~,middle}[/]"
    states:
      empty: { format: "[dim]desktop[/]" }
      floating: { italic: true }
```

## `ws`

Workspaces (hyprland, i3/sway). Clicking a workspace switches to it
(the shipped `left: goto` binding; unbind with `left: ~`).

Shipped defaults:

```yaml
format: "{name}"
cursor: pointer
current_only: false
monitor: self
persistent: []
show: ""
sort: compositor
item:
  padding: [0, 1]
  states:
    urgent: { fg: "@black", bg: "@urgent" }
    active: { fg: "@black", bg: "@active" }
    visible: { fg: "@active" }
    special: { fg: "@active", bg: "@special" }
on:
  left: goto
```

| Option | Default | Description |
|---|---|---|
| `current_only` | `false` | render only what is on screen |
| `monitor` | `self` | whose workspaces to show: `self`, `all`, or an output name |
| `persistent` | `[]` | workspaces drawn even when they don't exist: a list for every bar, or a mapping of output name to list |
| `show` | `""` | expression deciding per workspace whether it is drawn; empty draws all |
| `sort` | `compositor` | `compositor` (the compositor's order), `number` or `name` |

| Placeholder | Description |
|---|---|
| `{id}` | compositor workspace id |
| `{name}` | workspace name, with `special:` taken off |
| `{num}` | the number the name starts with (`1` in `1:web`), `-1` when it has none |
| `{label}` | the name without its number (`web` in `1:web`); the whole name when there is nothing after the number |
| `{monitor}` | output the workspace is on |
| `{windows}` | how many windows it holds |

The space on each side belongs to `item.padding`. If your format already
supplies those spaces, remove them or set `item.padding: 0`.

These states belong under **`item.states`**. To turn off the pop on
the active workspace, set `item: {effects: {spring: false}}`.

| State | Shipped styling | When |
|---|---|---|
| `urgent` | `fg: "@black", bg: "@urgent"` | workspace with an urgent window (applied per workspace segment) |
| `active` | `fg: "@black", bg: "@active"` | the focused workspace (per segment) |
| `visible` | `fg: "@active"` | on screen on its monitor, but without focus (per segment) |
| `special` | `fg: "@active", bg: "@special"` | special/scratchpad workspace (per segment) |
| `empty` | none | holds no windows (per segment) |
| `occupied` | none | holds at least one window (per segment) |
| `persistent` | none | persistent, by a compositor rule or `persistent:` (per segment) |

| Verb | Effect |
|---|---|
| `goto` | switch to the clicked workspace (shipped: `left`) |
| `goto-here` | pull the clicked workspace onto this bar's monitor and switch to it |
| `next` | switch to the next workspace this bar draws; `next wrap` goes round |
| `prev` | switch to the previous workspace this bar draws; `prev wrap` goes round |

### Multiple monitors

Each bar shows its own monitor's workspaces (`monitor: self`), which is
what a single-monitor setup was doing all along. Set `monitor: all` to
show every workspace on every bar, or name an output to pin a bar's list
to it:

```yaml
- ws:
    monitor: all
```

Exactly one workspace in the session is `active`: the one with keyboard
focus. The workspace displayed on each *other* monitor is `visible`, so
the bar on the screen you are not typing on still marks where you are.

`goto` focuses the workspace's monitor as well as the workspace, so
clicking the bar on your second screen moves you there even when the
workspace is empty.

Special/scratchpad workspaces are hyprland-only: sway keeps its
scratchpad out of the workspace list, so nothing there is ever `special`.

`current_only` is a plain option, so a user state can override it and a
binding can toggle that state; this shows only what is on screen after a
right click:

```yaml
- ws:
    states:
      focus: { current_only: true }
    on:
      right: { cycle: [focus] }
```

### Persistent workspaces

`persistent` draws workspaces that don't exist yet, so `1` to `5` stay
put while they are empty. A list goes on every bar; a mapping gives each
output its own:

```yaml
- ws:
    persistent: [1, 2, 3, 4, 5]
- ws:
    persistent:
      eDP-1: [1, 2, 3]
      HDMI-A-1: [4, 5]
```

Clicking one creates it. Where the compositor already places a
workspace, that wins over the list: a workspace alive on another output
stays there, and so does one a hyprland rule pins:

```lua
hl.workspace_rule({ workspace = "3", monitor = "HDMI-A-1" })
```

hyprland's own `persistent = true` on a rule works too, with no list at
all.
i3/sway keep their placement rules to themselves, so there the list
decides.

### Filtering and order

`show` sees every placeholder plus `states`, one flag per state above.
Hide empty workspaces but keep the one you are on:

```yaml
- ws:
    show: "windows > 0 || states.active || states.persistent"
```

A missing value makes the expression false; an expression that doesn't
give `true` or `false` is logged once and the workspace is drawn.

`sort: compositor` is the compositor's own order (hyprland: by id, i3:
by number), with persistent workspaces that don't exist yet slotted in
by number. `number` sorts by `{num}`, names without one last; `name`
sorts by name.

### Switching

`next` and `prev` walk the workspaces this bar draws, after `monitor`,
`persistent`, `sort`, `current_only` and `show`. They start from the
focused workspace, or the one on screen here when focus is on another
monitor, and stop at the ends unless given `wrap`:

```yaml
- ws:
    on:
      scroll-up: prev
      scroll-down: next wrap
      middle: goto-here
```

`goto-here` moves the clicked workspace to this bar's monitor instead of
jumping to wherever it lives.

Missing a module? [Write one](/docs/writing-a-module). It's a Go file, a
yaml file and an afternoon, assuming the daemon you are talking to has
documentation. It won't.
