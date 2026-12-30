# Memory

`ram` shows how much memory is in use. The text changes its color when the memory is almost
full.

![41%, 84% and 93% of the memory in use](/shots/module-ram.png)

This example shows the used and the total memory instead of a percentage:

```yaml
right:
  - ram:
      format: "{used:.1f}/{total:.1f} {unit}"
```

## Options

| Option | Default | What it does |
|---|---|---|
| `tick` | `10s` | time between updates |
| `unit` | `auto` | [unit](#units) of `{used}`, `{free}` and `{total}` |
| `use_si` | `false` | makes `auto` choose from kB, MB, GB and TB instead of KiB, MiB, GiB and TiB |
| `warn_at` | `80` | usage that turns on the state `warn`, in percent |
| `critical_at` | `90` | usage that turns on the state `critical`, in percent |

## Placeholders

| Placeholder | Value |
|---|---|
| `{used}` | used memory, which is the total memory without the available memory |
| `{free}` | available memory |
| `{total}` | total memory |
| `{percent}` | used memory in percent |
| `{free_percent}` | available memory in percent |
| `{unit}` | name of the unit, such as `GiB` |

`{used}`, `{free}` and `{total}` are in the selected [unit](#units), rounded to two decimals. A [number
format](/docs/format-strings#numbers-and-text) such as `{used:.1f}` changes that.

The available memory is `MemAvailable` from `/proc/meminfo`, the same value as in the column
"available" of `free`. It's an estimate by the kernel of how much memory programs can still use
without swapping. It includes the page cache and other memory that the kernel can reclaim, so a
large cache doesn't count as used memory. On FreeBSD, it's the sum of the free, inactive, cached and
laundry memory.

## Units

| `unit` | |
|---|---|
| `auto` | the largest unit in which the total memory is at least 1 |
| `B`, `KiB`, `MiB`, `GiB`, `TiB` | steps of 1024 |
| `kB`, `MB`, `GB`, `TB` | steps of 1000 |

Upper and lower case make no difference in the config. `use_si` is only used by `auto`.

## States

| State | When it's active | Default |
|---|---|---|
| `warn` | `{percent}` is at or above `warn_at`, but below `critical_at` | `fg: "@warning"` |
| `critical` | `{percent}` is at or above `critical_at` | `fg: "@urgent"` |

## Examples

The percentage is on the bar, and a tooltip has the amounts:

```yaml
right:
  - ram:
      tooltip: "{used:.1f} of {total:.1f} {unit} used, {free:.1f} {unit} available"
```

A click switches between the percentage and the amounts, with a [user
state](/docs/styling#user-states):

```yaml
right:
  - ram:
      states:
        amounts: {format: "{used:.1f}/{total:.1f} {unit}"}
      on:
        left: {set: amounts}
```

## Defaults

```yaml
format: "{percent}%"
tick: 10s
unit: auto
use_si: false
warn_at: 80
critical_at: 90
states:
  warn: { fg: "@warning" }
  critical: { fg: "@urgent" }
```
