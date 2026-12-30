# Battery

`battery` shows the charge of the battery. The text changes its color when the battery is
low, and shows the remaining time while the pointer is over it. The data comes from upower, or
from the kernel if upower isn't available.

![Discharging, charging, fully charged, below 30%, below 15%, and with the pointer over the module](/shots/module-battery.png)

This example adds a space after the icon, changes the color earlier, and shows the remaining
time in a tooltip instead:

```yaml
right:
  - battery:
      format: "{icon} {percent}%"
      warn_at: 40
      critical_at: 20
      tooltip: "{hours} h {minutes} min"
      states:
        hover: ~
```

## Options

| Option | Default | What it does |
|---|---|---|
| `warn_at` | `30` | charge that turns on the state `warn`, in percent |
| `critical_at` | `15` | charge that turns on the state `critical`, in percent |
| `icons` | 11 icons | [icons for `{icon}`](#icons), from empty to full |
| `backend` | `auto` | [where the data comes from](#backend): `auto`, `upower` or `sysfs` |

### Icons

The list of icons can have any length. The range from 0 to 100% is divided equally between
the icons, so with four of them, the icon changes at 25%, 50% and 75%.

By default, the states `charging` and `charged` have their own `icons`. This example uses three
icons, and a different one while the battery is charging or full:

```yaml
right:
  - battery:
      icons: ["󰁺", "󰁾", "󰁹"]
      states:
        charging: {icons: ["󰂄"]}
        charged: {icons: ["󰂄"]}
```

### Backend

| `backend` | What it does |
|---|---|
| `auto` | uses upower, and `sysfs` if upower isn't available or has no battery |
| `upower` | only uses upower |
| `sysfs` | reads the battery from the kernel, in `/sys/class/power_supply`, or in `hw.acpi.battery` on FreeBSD |

With `sysfs`, the module updates every 30 seconds, and right away when the charger is plugged
in or unplugged. Several batteries are shown as one, the same as with upower. The batteries of
mice and headsets aren't counted.

`backend` is only read when the module starts, so a [state](/docs/styling#states) can't change
it.

## Placeholders

| Placeholder | Value |
|---|---|
| `{icon}` | icon for the current charge |
| `{percent}` | charge in percent |
| `{hours}` | hours until the battery is full while charging, and until it's empty otherwise |
| `{minutes}` | minutes in addition to `{hours}`, from 0 to 59 |

The remaining time is an estimate. With `sysfs`, it's calculated from the current power usage,
so it changes more often than the one from upower. On FreeBSD, `sysfs` only has an estimate while the
battery is discharging. `{hours}` and `{minutes}` are both 0 when
there's no estimate, which is the case for a full battery.

## States

| State | When it's active | Default |
|---|---|---|
| `warn` | the charge is at or below `warn_at`, but above `critical_at` | `fg: "@warning"` |
| `critical` | the charge is at or below `critical_at` | `fg: "@urgent"` |
| `charging` | the battery is charging | `icons`: 11 icons |
| `charged` | the battery is fully charged | `icons: ["󱟢"]` |
| `hover` | the pointer is over the module | `format: "{hours} hrs {minutes} mins"` |

`warn` and `critical` are also active while the battery is charging. If `charging` sets the same
key as `warn` or `critical`, the value of `charging` is used.

When charging stops at a limit, such as 80%, the battery is neither charging nor fully
charged. Both states are off, and the module shows the same icons as
without a charger.

## Examples

The module is hidden while the battery is fully charged, and green while it's charging:

```yaml
right:
  - battery:
      states:
        charging: {fg: "@good"}
        charged: {format: ""}
```

Only the icon is shown until the charge drops to 30%:

```yaml
right:
  - battery:
      format: "{icon}"
      states:
        warn: {format: "{icon}{percent}%"}
        critical: {format: "{icon}{percent}%"}
```

## Defaults

```yaml
format: "{icon}{percent}%"
icons: ["󰂃", "󰁺", "󰁻", "󰁼", "󰁽", "󰁾", "󰁿", "󰂀", "󰂁", "󰂂", "󰁹"]
warn_at: 30
critical_at: 15
backend: auto
states:
  warn: { fg: "@warning" }
  critical: { fg: "@urgent" }
  charging: { icons: ["󰢟", "󰢜", "󰂆", "󰂇", "󰂈", "󰢝", "󰂉", "󰢞", "󰂊", "󰂋", "󰂅"] }
  charged: { icons: ["󱟢"] }
  hover: { format: "{hours} hrs {minutes} mins" }
```
