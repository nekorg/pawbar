# Backlight

`backlight` shows the brightness of the monitor, and scrolling on the module changes it. It
works with laptop screens, and with external monitors that support DDC/CI.

![The icon at 15%, 40%, 65% and 100%](/shots/module-backlight.png)

This example changes the brightness in smaller steps, and sets it to 100% on a middle click:

```yaml
right:
  - backlight:
      on:
        scroll-up: change +2
        scroll-down: change -2
        middle: change 100
```

Laptop screens work without any setup. External monitors need [access to the
monitor](#permissions).

## Options

| Option | Default | What it does |
|---|---|---|
| `icons` | `["󰃞", "󰃟", "󰃝", "󰃠"]` | icons for `{icon}`, from dark to bright |
| `monitor` | `self` | the monitor to control: `self` for the one with the bar, or a name such as `DP-1` |
| `backend` | `auto` | [how the brightness is changed](#laptop-screens-and-external-monitors): `auto`, `sysfs` or `ddc` |
| `tick` | `10s` | how often the brightness is read over DDC/CI; `0` turns it off |

The list of icons can have any length. The range from 0 to 100% is divided equally between the
icons. With the four default icons, the icon changes at 25%, 50% and 75%.

DDC/CI has no notification for a brightness that was changed with the buttons of the monitor, so
the module reads the value again after each `tick`. The kernel sends a udev event for every
change of a laptop screen, and `tick` isn't used there.

`monitor`, `backend` and `tick` are only read when the module starts, so a [state](/docs/styling#states)
can't change them.

## Placeholders

| Placeholder | Value |
|---|---|
| `{icon}` | icon for the current brightness |
| `{percent}` | brightness in percent |
| `{now}` | raw brightness value, as reported by the hardware |
| `{max}` | highest possible value of `{now}` |
| `{backend}` | the backend that is in use, `sysfs` or `ddc` |

## Actions

| Action | Default binding | What it does |
|---|---|---|
| `change` | `scroll-up` with `+5`, `scroll-down` with `-5` | changes the brightness, or sets it to a value |

`change` takes a number in percent. With a sign, it raises or lowers the brightness by that much.
Without a sign, it sets the brightness to that value:

| Binding | What it does |
|---|---|
| `scroll-up: change +2` | raises the brightness by 2% |
| `scroll-down: change -2` | lowers the brightness by 2% |
| `middle: change 50` | sets the brightness to 50% |

The brightness can go down to 0%, which turns some screens off completely.

On a touchpad, the brightness follows the fingers instead of changing in steps. `smooth` under
[`bar.scroll`](/docs/mouse#scroll) turns this off.

If [effects](/docs/effects) are turned on, the background of the module is filled up to the
current brightness while the pointer is over it, and for a moment after the brightness changes.
This is the `meter` effect, and `effects: {meter: false}` in the entry removes it.

The module has no states of its own.

## Laptop screens and external monitors

| `backend` | What it does |
|---|---|
| `auto` | selects the backend for each monitor |
| `sysfs` | uses the backlight devices of the kernel in `/sys/class/backlight`, or in `/dev/backlight` on FreeBSD, for laptop screens |
| `ddc` | uses DDC/CI over I2C, for external monitors, only on Linux |

`auto` checks these in order, and uses the first one that is available:

1. The backlight device that the kernel assigns to the monitor. This is the case for laptop
   screens.
2. DDC/CI, if the monitor is connected and has an I2C bus. This is the case for external monitors.
3. Any other backlight device. On a laptop, the bar on an external monitor without DDC/CI
   therefore controls the laptop screen.

The backlight device comes first because many laptop screens also have an I2C bus, through the
AUX channel of DisplayPort, but don't support DDC/CI on it.

Some monitors don't respond to DDC/CI in the first seconds after they're turned on. In the
meantime, `auto` uses the backlight device from step 3, if there is one. pawbar tries DDC/CI again
with increasing pauses of up to a minute, and switches to it when the monitor responds. The same
happens with a monitor that was turned off, or was set to another input.

With `backend: ddc`, there is no fallback to a backlight device. `backend: sysfs` never accesses
the I2C bus.

To use different settings for one monitor, the entry goes under
[`outputs`](/docs/bar#per-output-overrides):

```yaml
right: [backlight, clock]
outputs:
  DP-1:
    right:
      - backlight: {backend: ddc, tick: 30s}
      - clock
```

## Permissions

### Laptop screens

pawbar sets the brightness through logind, which allows it for the active session without a group,
a udev rule or a password. On a system without logind, pawbar writes to
`/sys/class/backlight/*/brightness`, for which the user has to be in the group `video`. If that
fails too, it uses `brightnessctl` if it's installed.

On FreeBSD, pawbar writes to `/dev/backlight/*`, and the user has to be in the group `video`.

### External monitors

DDC/CI needs the kernel module `i2c-dev`. These commands load it now, and on every start:

```sh
sudo modprobe i2c-dev
echo i2c-dev | sudo tee /etc/modules-load.d/i2c-dev.conf
```

The user also needs read and write access to `/dev/i2c-*`. `ddcutil` 2.0 or newer installs udev
rules that give the logged-in user access through `uaccess`, so nothing else is needed.
`getfacl /dev/i2c-*` shows whether the rules are active. Without `ddcutil`, a group and a udev
rule do the same:

```sh
sudo groupadd -f i2c
sudo usermod -aG i2c $USER
echo 'KERNEL=="i2c-[0-9]*", GROUP="i2c", MODE="0660"' | sudo tee /etc/udev/rules.d/45-pawbar-i2c.rules
sudo udevadm control --reload
sudo udevadm trigger
```

The new group is active after the next login.

`ddcutil detect` lists the monitors that respond. If a monitor is missing there, pawbar can't
control it either. DDC/CI can also be turned off in the menu of the monitor itself. With the
proprietary Nvidia driver it often doesn't work, because the I2C buses of that driver are
frequently not connected to the DDC channel of the monitor.

If `ddcutil-service` is installed, pawbar uses it instead of accessing the I2C bus itself. It's
optional. The service runs in the background on D-Bus, and includes the workarounds of
`libddcutil` for monitors that don't fully follow the DDC/CI standard. It runs as the same user,
so it needs the same access to `/dev/i2c-*`.

## Example

The number is only shown while the pointer is over the module:

```yaml
right:
  - backlight:
      format: "{icon}"
      states:
        hover: {format: "{icon}{percent}%"}
```

## Defaults

```yaml
format: "{icon}{percent}%"
icons: ["󰃞", "󰃟", "󰃝", "󰃠"]
backend: auto
monitor: self
tick: 10s
on:
  scroll-up: change +5
  scroll-down: change -5
```
