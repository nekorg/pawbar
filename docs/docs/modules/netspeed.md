# Network speed

`netspeed` shows the current download and upload speed.

![Download and upload speed, and the module without a connection](/shots/module-netspeed.png)

This example shows the speed in megabits per second, the unit that internet providers use, and
only measures cable connections:

```yaml
right:
  - netspeed:
      interface: "en*"
      bits: true
      unit: MB
```

## Options

| Option | Default | What it does |
|---|---|---|
| `interface` | `auto` | the [network interfaces](#interfaces) to measure |
| `tick` | `1s` | sample interval |
| `unit` | `auto` | [unit](#units) of the speed |
| `use_si` | `false` | makes `auto` choose from kB, MB, GB and TB instead of KiB, MiB, GiB and TiB |
| `bits` | `false` | shows bits instead of bytes, such as `Mb` instead of `MB` |
| `smoothing` | `0` | weight of the previous value in each new one, from `0` (off) up to, but not including, `1` |

The speed is calculated from the byte counters of the kernel and the time that actually passed
since the previous sample, so a delayed update doesn't show a peak. If a counter is reset, for
example because an adapter was unplugged, the speed is 0 for one update.

`smoothing` is an exponential moving average. With `0.8`, a new value consists of 80% of the
previous value and 20% of the measured speed. Higher values hide short peaks, and take longer to
show a real change.

### Interfaces

| `interface` | What is measured |
|---|---|
| `auto` | the interface that the kernel uses for internet traffic |
| `all` | all interfaces together, except the loopback interface |
| a name, such as `wlan0` | this interface |
| a pattern, such as `en*` or `wl*` | all interfaces with a matching name, together |

`auto` asks the kernel for the route to a public address, the same way as `ip route get 1.1.1.1`.
Policy routing is taken into account, and nothing is sent to that address. With a VPN that
routes all traffic, the result is the tunnel interface. Changes to routes and interfaces arrive
as netlink events, so a switch from Wi-Fi to Ethernet is shown immediately and not with the next
`tick`.

`all` adds up every interface that is up, including bridges, tunnels, and the veth interfaces of
containers. A packet that passes through one of them and a physical interface is counted twice.
A pattern that only matches the physical interfaces avoids that.

`ip link` lists the names of all interfaces.

### Units

| `unit` | |
|---|---|
| `auto` | the largest unit in which the number is at least 1, separately for each number |
| `B`, `KiB`, `MiB`, `GiB`, `TiB` | steps of 1024 |
| `kB`, `MB`, `GB`, `TB` | steps of 1000 |

Upper and lower case make no difference in the config. `use_si` is only used by `auto`. With
`bits: true`, the units are written with a small b, and `unit: MB` shows `Mb`.

## Placeholders

| Placeholder | Value |
|---|---|
| `{down}` | download speed with its unit, such as `1.2MiB` |
| `{up}` | upload speed with its unit |
| `{total}` | download and upload speed together, with the unit |
| `{down_bps}` | download speed as a plain number, in bytes per second |
| `{up_bps}` | upload speed as a plain number, in bytes per second |
| `{total_bps}` | download and upload speed together as a plain number, in bytes per second |
| `{interface}` | names of the measured interfaces, separated by commas |
| `{count}` | number of measured interfaces |

`{down}`, `{up}` and `{total}` have one decimal below 10, and none from 10 on. The plain
numbers are meant for [conditions](/docs/styling#data-states) and
[expressions](/docs/format-strings#expressions). They are always bytes, even with
`bits: true`.

## States

| State | When it's active | Default |
|---|---|---|
| `disconnected` | none of the measured interfaces is up, or `auto` finds no connection to the internet | `format: "↓- ↑-"`, `dim: true` |

## Examples

The color changes above 5 MB per second, and a tooltip has the name of the interface:

```yaml
right:
  - netspeed:
      tooltip: "{interface}"
      states:
        busy: {when: "total_bps > 5e6", fg: "@warning"}
```

The numbers always take the same space, so the modules next to them don't move:

```yaml
right:
  - netspeed: "↓{down:7} ↑{up:7}"
```

## Defaults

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
