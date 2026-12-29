# CPU

`cpu` shows the CPU usage as an average over all cores. The text turns yellow
and then red when the usage stays high for a while.

![12% usage, and 97% in red](/shots/module-cpu.png)

This example updates every second, and changes the color sooner:

```yaml
right:
  - cpu:
      tick: 1s
      warn_at: 60
      critical_at: 80
      for: 3s
```

## Options

| Option | Default | What it does |
|---|---|---|
| `tick` | `3s` | sample interval |
| `warn_at` | `80` | usage that turns on the state `warn`, in percent |
| `critical_at` | `90` | usage that turns on the state `critical`, in percent |
| `for` | `7s` | how long the usage has to stay that high until the state is turned on |

Each sample is the average usage since the previous one, so a longer `tick` also smooths out
short peaks. The states are evaluated with each sample, so `for` is effectively rounded up to a
multiple of `tick`. With the defaults, `critical` turns on 9 seconds after the first high sample.

## Placeholders

| Placeholder | Value |
|---|---|
| `{percent}` | usage in percent |

## States

| State | When it's active | Default |
|---|---|---|
| `warn` | the usage has been at or above `warn_at` for the time set by `for`, and `critical` is off | `fg: "@warning"` |
| `critical` | the usage has been at or above `critical_at` for the time set by `for` | `fg: "@urgent"` |

A state is turned off as soon as an update shows a usage below its limit.

## Examples

The module is only visible while the usage is very high:

```yaml
right:
  - cpu:
      format: ""
      states:
        critical: {format: "{percent}%"}
```

A click opens a system monitor:

```yaml
right:
  - cpu:
      on:
        left: {run: "kitty btop"}
```

## Defaults

```yaml
format: "{percent}%"
tick: 3s
warn_at: 80
critical_at: 90
for: 7s
states:
  warn: { fg: "@warning" }
  critical: { fg: "@urgent" }
```
