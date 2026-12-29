# Disk

`disk` shows how full a file system is. The text changes its color when the space runs out.

![41%, 84% and 93% of the space in use](/shots/module-disk.png)

This example shows the free space of the file system that contains `/home`:

```yaml
right:
  - disk:
      path: /home
      format: "{free:.0f} {unit}"
```

## Options

| Option | Default | What it does |
|---|---|---|
| `path` | `/` | the mount point of the file system, or any other path on it |
| `tick` | `10s` | time between updates |
| `unit` | `auto` | [unit](#units) of `{used}`, `{free}` and `{total}` |
| `use_si` | `false` | makes `auto` choose from kB, MB, GB and TB instead of KiB, MiB, GiB and TiB |
| `warn_at` | `80` | usage that turns on the state `warn`, in percent |
| `critical_at` | `90` | usage that turns on the state `critical`, in percent |

`path` has to be an absolute path; `~` and variables aren't expanded. If the path doesn't exist,
the module shows 0%, and the error is in the log.

## Placeholders

| Placeholder | Value |
|---|---|
| `{used}` | used space |
| `{free}` | space that is available to unprivileged users |
| `{total}` | size of the file system |
| `{percent}` | `{used}` in percent of `{total}` |
| `{free_percent}` | 100 minus `{percent}` |
| `{unit}` | name of the unit, such as `GiB` |

`{used}`, `{free}` and `{total}` are in the selected [unit](#units), rounded to two decimals. A [number
format](/docs/format-strings#numbers-and-text) such as `{free:.0f}` changes that.

Some file systems reserve blocks for root, by default 5% on ext4. `{free}` doesn't include the
reserved blocks, so `{used}` and `{free}` add up to less than `{total}`.

## Units

| `unit` | |
|---|---|
| `auto` | the largest unit in which the size of the file system is at least 1 |
| `B`, `KiB`, `MiB`, `GiB`, `TiB` | steps of 1024 |
| `kB`, `MB`, `GB`, `TB` | steps of 1000 |

Upper and lower case make no difference in the config. `use_si` is only used by `auto`.

## States

| State | When it's active | Default |
|---|---|---|
| `warn` | the usage is at or above `warn_at`, but below `critical_at` | `fg: "@warning"` |
| `critical` | the usage is at or above `critical_at` | `fg: "@urgent"` |

The usage for the states is calculated like the column "Use%" of `df`, as `{used}` in percent of
`{used}` and `{free}` together. The blocks reserved for root aren't part of it, so on ext4 it's a
few percent higher than `{percent}`.

## Examples

Two file systems next to each other:

```yaml
right:
  - disk: "/ {percent}%"
  - disk:
      path: /home
      format: "/home {percent}%"
```

The module is hidden until the file system is 80% full:

```yaml
right:
  - disk:
      format: ""
      states:
        warn: {format: "{free:.0f} {unit} left"}
        critical: {format: "{free:.0f} {unit} left"}
```

## Defaults

```yaml
format: "{percent}%"
tick: 10s
path: /
unit: auto
use_si: false
warn_at: 80
critical_at: 90
states:
  warn: { fg: "@warning" }
  critical: { fg: "@urgent" }
```
