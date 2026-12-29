# Clock

`clock` shows the date and the time. A right click opens a calendar.

![The clock with its default format](/shots/clock.png)

This example shows the weekday and leaves out the seconds:

```yaml
right:
  - clock: "{time:%a %-d %b, %H:%M}"
```

## Options

| Option | Default | What it does |
|---|---|---|
| `auto_tick` | `true` | derives the update interval from the smallest unit of time in the active `format` |
| `tick` | `5s` | fixed update interval, only used with `auto_tick: false` |

`auto_tick` uses these intervals:

| Smallest unit in `format` | Update interval |
|---|---|
| milliseconds, such as `%L` | 1 millisecond |
| seconds, such as `%S` or `%T` | 1 second |
| minutes, such as `%M` or `%R` | 1 minute |
| hours, such as `%H` or `%p` | 1 hour |
| days or longer, such as `%d`, `%a` or `%Y` | 1 day, at midnight |

Updates are aligned to the wall clock in the local time zone, so `%M` changes exactly on the
minute. This also applies to a fixed `tick`. With `5s`, the clock updates at 0, 5, 10 seconds and
so on. After a suspend, it updates immediately.

If a [state](/docs/styling#states) such as `hover` sets a `format`, the interval follows that one
while the state is active.

The interval of the tooltip is always derived from its own `format`, even with `auto_tick: false`.

## Placeholders

| Placeholder | Value |
|---|---|
| `{time}` | the current date and time |

The part after the colon is a strftime layout. Its codes, such as `%H` and `%M`, are listed in
[Dates and times](/docs/format-strings#dates-and-times). `{time}` without any codes is the same as
`{time:%H:%M}`.

## Actions

| Action | Default binding | What it does |
|---|---|---|
| `calendar` | `right` | opens the [calendar](#calendar) |

## Calendar

![The calendar with the current day highlighted](/shots/calendar.png)

The calendar opens with the current month. Scrolling, or an arrow key, goes to the next or the
previous month. The current day is highlighted, and in the other months, the same day has a
weaker highlight. The weeks start on Sunday. You can complain about that, ISO 8601 already does.

The colors come from the [menu theme](/docs/mouse#menu-theme). The current day uses the colors
of a menu entry under the pointer.

## Examples

The time is on the bar, and the complete date in a tooltip:

```yaml
right:
  - clock:
      format: "{time:%H:%M}"
      tooltip: "{time:%A, %-d %B %Y}"
```

The calendar opens when the pointer is over the clock:

```yaml
right:
  - clock:
      on:
        hover: calendar
```

## Defaults

```yaml
format: "{time:%Y-%m-%d %H:%M:%S}"
tick: 5s
auto_tick: true
on:
  right: calendar
```
