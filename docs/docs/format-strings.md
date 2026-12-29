# Format strings

`format` is the text a module shows. It's normal text with placeholders in braces, which
are replaced by the values of the module:

```yaml
right:
  - battery: {format: "{icon} {percent}%"}
  - clock: {format: "{time:%H:%M}"}
```

Every module has its own placeholders, listed on the [Modules](/docs/modules) page.
[Tooltips](/docs/mouse#tooltips) use the same syntax and the same placeholders.

## Syntax

| Syntax | What it does |
|---|---|
| `{name}` | shows the value of a placeholder |
| `{name:spec}` | shows it with a certain [width or precision](#numbers-and-text), or as a [date or time](#dates-and-times) |
| `{name~}` | [elastic text](#elastic-text), which gets shorter when the bar is full |
| `{expression}` | shows the result of an [expression](#expressions) |
| `[style]text[/]` | changes the [style](#inline-styles) of a part of the text |
| `\n` | starts a new line, on a bar with more than one [row](/docs/bar#position-and-size) |
| <code>&#123;&#123;</code>, <code>&#125;&#125;</code>, `[[`, `]]` | the characters `{`, `}`, `[` and `]` themselves |

Put a format in double quotes. YAML would read a `{` or `[` at the start as a mapping or a
list, and `\n` only works in double quotes.

A module with an empty format, `format: ""`, isn't drawn at all, including its background
and padding. In a [state](/docs/styling#states), that hides the module while the state is
active.

## Numbers and text

The part after the colon is a format of Go's [`fmt`](https://pkg.go.dev/fmt#hdr-Printing)
package, without the `%`. These are the useful ones:

| Example | What it does | Result |
|---|---|---|
| `{percent:3}` | at least 3 characters wide, aligned to the right | `·68` |
| `{percent:-3}` | the same, aligned to the left | `68·` |
| `{percent:03}` | filled up with zeros | `068` |
| `{title:.8}` | at most 8 characters | `Under Pr` |
| `{load:.2f}` | 2 decimal places | `0.42` |

The dots in the first two results stand for spaces. A fixed width keeps the modules next to
it from moving when the number gets longer. The number formats don't work with text; `{title:.2f}`
is an error in the config.

## Dates and times

For a time, such as `time` of the [clock](/docs/modules/clock), the part after the colon is
made of the codes known from `strftime` and `date`. Without it, the time is shown as
`%H:%M`.

```yaml
- clock: {format: "{time:%A %-d %B, %H:%M}"}    # Thursday 10 December, 14:32
```

::: details All codes

The examples are for Thursday, 10 December 2026, 14:32:05.

| Code | What it shows | Example |
|---|---|---|
| `%H` | hour, 24 hours | `14` |
| `%k` | the same, filled up with a space instead of a zero | `14` |
| `%I` | hour, 12 hours | `02` |
| `%l` | the same, filled up with a space instead of a zero | ` 2` |
| `%p`, `%P` | half of the day | `PM`, `pm` |
| `%M` | minute | `32` |
| `%S` | second | `05` |
| `%f` | microsecond | `000000` |
| `%s` | seconds since 1970 | `1796913125` |
| `%d` | day of the month | `10` |
| `%e` | the same, filled up with a space instead of a zero | `10` |
| `%j` | day of the year | `344` |
| `%A`, `%a` | day of the week | `Thursday`, `Thu` |
| `%u` | day of the week, Monday is 1 and Sunday is 7 | `4` |
| `%w` | day of the week, Sunday is 0 | `4` |
| `%m` | month | `12` |
| `%B`, `%b`, `%h` | name of the month | `December`, `Dec`, `Dec` |
| `%Y`, `%y` | year | `2026`, `26` |
| `%C` | century | `20` |
| `%V` | ISO week | `50` |
| `%G`, `%g` | year the ISO week belongs to | `2026`, `26` |
| `%U` | week of the year, starting on Sundays | `49` |
| `%W` | week of the year, starting on Mondays | `49` |
| `%Z` | name of the time zone | `UTC` |
| `%z`, `%:z`, `%::z` | offset of the time zone | `+0000`, `+00:00`, `+00:00:00` |
| `%R` | `%H:%M` | `14:32` |
| `%T`, `%X` | `%H:%M:%S` | `14:32:05` |
| `%r` | `%I:%M:%S %p` | `02:32:05 PM` |
| `%F` | `%Y-%m-%d` | `2026-12-10` |
| `%D`, `%x` | `%m/%d/%y` | `12/10/26` |
| `%v` | `%e-%b-%Y` | `10-Dec-2026` |
| `%c` | `%a %b %e %H:%M:%S %Y` | `Thu Dec 10 14:32:05 2026` |
| `%+` | the same with `%Z` before the year | `Thu Dec 10 14:32:05 UTC 2026` |
| `%n`, `%t`, `%%` | new line, tab, percent sign | |

These go between the `%` and the letter:

| Modifier | What it does | Example |
|---|---|---|
| `-` | no filling up | `%-I` is `2` |
| `_` | fill up with spaces | `%_I` is ` 2` |
| `0` | fill up with zeros | `%0e` is `10`, or `01` on the first |
| `^` | uppercase | `%^a` is `THU` |
| `#` | swap uppercase and lowercase | `%#p` is `pm` |
| a number | width | `%4H` is `0014` |

:::

Names of days and months are always in English.

## Expressions

Braces can also contain a calculation, a condition or a function call:

```yaml
right:
  - volume: {format: "{percent > 100 ? '!' : ''}{percent}%"}
  - ram: {format: "{fmt(used / total * 100, '.1f')}%"}
  - window: {format: "{upper(class)}"}
```

The language is [Expr](https://expr-lang.org/docs/language-definition), and everything in
its documentation works here. Text inside an expression goes in single quotes, because the
format itself is already in double quotes.

| Operators | What they do |
|---|---|
| `+`, `-`, `*`, `/`, `%`, `^` | calculate; `%` is the remainder, `^` is the power, and `+` also joins texts |
| `==`, `!=`, `<`, `<=`, `>`, `>=` | compare |
| `&&`, `\|\|`, `!` | and, or, not |
| `a ? b : c` | `b` if `a` is true, otherwise `c` |
| `a ?? b` | `b` if `a` doesn't exist, for [lookup tables](#lookup-tables) |
| `contains`, `startsWith`, `endsWith` | search in a text: `title contains 'YouTube'` |
| `matches` | compare a text with a regular expression: `title matches '^[0-9]'` |
| `in` | search in a list or range: `percent in 1..50`, `class in ['kitty', 'foot']` |
| `\|` | pass a value on to a function: `title \| trim() \| upper()` |

`:spec` and `~` only work directly after the name of a placeholder. In an expression, these
functions do the same:

| Function | What it does |
|---|---|
| `fmt(value, spec)` | the same as `{value:spec}`, for numbers, texts and times |
| `shrink(text)`, `shrink(text, weight)`, `shrink(text, weight, 'middle')` | [elastic text](#elastic-text), the same as `{text~}`, `{text~weight}` and `{text~weight,middle}` |
| `style(text, style)` | the same as `[style]text[/]`, but the style can be the result of an expression |
| `clamp(number, low, high)` | keeps a number between two limits |
| `sub(text, regex, replacement)` | [replaces](#replacing-text) parts of a text |

Expr adds many of its own. The ones I'd expect to be useful in a bar:

| Function | What it does |
|---|---|
| `upper(text)`, `lower(text)` | uppercase, lowercase |
| `trim(text)`, `trimPrefix(text, start)`, `trimSuffix(text, end)` | remove spaces or a certain text from the ends |
| `replace(text, old, new)` | replaces a text, without a regular expression |
| `split(text, separator)`, `join(list, separator)` | cut a text into a list, and back; `split(title, ' - ')[0]` is the first part |
| `len(text)` | length |
| `round(number)`, `floor(number)`, `ceil(number)`, `abs(number)` | round, or remove the sign |
| `min(a, b)`, `max(a, b)` | the smaller or larger one |
| `int(value)`, `float(value)`, `string(value)` | convert to another type |

A time has the [methods of Go](https://pkg.go.dev/time#Time), such as
`{time.Hour() < 12 ? 'morning' : 'afternoon'}`.

If a placeholder has the same name as a function, like `max` of `backlight`, then `max` is
the placeholder and `max(a, b)` is the function.

### Replacing text

`sub` replaces every match of a regular expression. The third argument is the replacement,
in which `$1` is the first group. The expression has
[RE2 syntax](https://github.com/google/re2/wiki/Syntax) and goes in backticks, because a
backslash has a meaning of its own in single quotes. YAML also changes backslashes in double
quotes, so they have to be doubled there:

```yaml
left:
  # "Inbox — Mozilla Firefox" becomes "Inbox"
  - window: {format: "{sub(title, `\\s+—\\s+Mozilla Firefox$`, '')}"}
  # the same in single quotes, which YAML leaves alone
  - window: {format: '{sub(title, `\s+—\s+Mozilla Firefox$`, "")}'}
  # "1:web" becomes "web"
  - ws: {format: "{sub(name, `^\\d+:(.*)`, '$1')}"}
```

## Inline styles

A tag in square brackets changes the style of the text after it, until `[/]`:

```yaml
- volume: {format: "{icon} [bold @accent]{percent}[/]%"}
- window:
    format: "[@accent]{class}[/] [dim italic]on workspace[/]
      [#1a1b26 on @warning] {workspace} [/]"
- clock: {format: "[bold]{time:%H:%M}[/] [dim]{time:%d %b}[/]"}
```

![Three modules, each with several colors and text styles](/shots/format-inline.png)

A tag can have any number of these, separated by spaces:

| In a tag | What it does |
|---|---|
| a [color](/docs/styling#colors), `fg:color` | text color |
| `on color`, `bg:color` | background color |
| `bold` or `b` | bold |
| `italic` or `i` | italic |
| `underline` or `u` | underlined |
| `strikethrough`, `strike` or `s` | crossed out |
| `dim`, `blink`, `reverse` | the same as the [style keys](/docs/styling#style-keys) |
| `nobold` or `!bold`, and the same for the others | turns an attribute off that the module has on |
| `scale:2`, `size:2/3`, `valign:bottom`, `halign:center` | [text size](/docs/styling#text-size), instead of the module's `text_size`; `size` is what's called `fraction` there |

Tags can be nested, and an inner one only changes what it names. `[/]` ends the innermost
tag and `[/all]` ends all of them. A tag that isn't closed applies until the end of the
format.

A tag is always the same. For a style that depends on a value, use `style`:

```yaml
- cpu:
    format: "{style(string(cpu), cpu > 80 ? 'bold @urgent' : 'dim')}%"
```

To change the whole module instead of a part of its text, a
[state with `when`](/docs/styling#states) is simpler.

## Lookup tables

`maps` contains tables that turn one value into another, such as the name of a program into
an icon. A format reads them with `maps.table[key]`:

```yaml
- window:
    format: "{maps.icons[class] ?? '󰖯'} {title~}"
    maps:
      icons:
        kitty: "󰄛"
        firefox: "󰈹"
```

If the table doesn't have the key, the value after `??` is used. Without a `??`, nothing is
shown.

The values can be text, numbers, `true` or `false`. The keys are always text, so a number
has to be converted before it's looked up, as in `{maps.names[string(id)] ?? id}`.

`maps` can be in an entry, a state, or the [theme](/docs/styling#theme). They're merged key
by key, so the theme can have the icons for all monitors, and an entry can add to them:

| In the config | What it does |
|---|---|
| `maps: ~` | removes all tables that come from the theme or the defaults |
| `maps: {icons: ~}` | removes one table |
| `maps: {icons: {kitty: ~}}` | removes one key |

A table in `theme.defaults` works in every module, so it can also give names to icons that are used
more than once:

```yaml
theme:
  defaults:
    maps:
      icons: {play: "\U000F040A", heart: "\U000F02D1"}
right:
  - mpris: {format: "{maps.icons.play} {title~}"}
```

## Elastic text

If the modules don't fit on the bar, something is cut off at the end of the left part or
the start of the right part. A `~` after the name of a placeholder makes its text elastic.
It then gets shorter before anything else is touched:

```yaml
- mpris:
    states:
      playing: {format: "{title~} • {artists~}"}
```

With more than one elastic text in the same part of the bar, the longest gets shorter first,
until the others are just as long. A number after the `~` is a weight. With
`{title~2} • {artists~}`, the title keeps twice as much space as the artists. The picture
shows the same module without `~`, with it, and with the weight:

![Without elastic text the artist is cut off, with it the title is shortened, and with the weight more of the title is left](/shots/format-elastic.png)

The text is cut at its end, unless there's a position after a comma:

| Syntax | What's left |
|---|---|
| `{title~}` or `{title~,end}` | the start |
| `{title~,middle}` | the start and the end |
| `{title~,start}` | the end |

![The same path cut at the end, in the middle and at the start](/shots/format-cut.png)

- Everything can be combined in the order of `{title~2,middle:.60}`.
- Cutting in the middle only works on a bar with one row, for text in the bar's own font. If
  the bar has several rows, the module sets its own `font`, or the text is in a
  [complex script](/docs/how-it-works#complex-scripts) such as Arabic or Hindi,
  `{title~,middle}` cuts the end of the text instead.
- In an expression, `shrink` has to be the outermost function, as in `{shrink(replace(title, "_", " "))}`.
  Only `upper` and `lower` also work around it.
- `bar.overflow` has the [shortest length and the `…`](/docs/bar#overflow).

## Compact formats

`format` can also be a list, from the longest text to the shortest. The bar shows the first
one that fits. pawbar doesn't check that each format is really shorter then the one before
it, so the order in the list has to be right:

```yaml
right:
  - volume:
      format: ["{icon} {percent}%", "{icon}"]
  - battery:
      format:
        - "{icon} {percent}% ({hours}h {minutes}m)"
        - "{icon} {percent}%"
        - "{icon}"
  - clock:
      format:
        - "{time:%A %d %B, %H:%M}"
        - "{time:%a %d %b, %H:%M}"
        - "{time:%H:%M}"
```

![The same three modules on a wide, a narrower and a very narrow bar, with less text each time](/shots/format-compact.png)

When the bar runs out of space, this happens in order:

1. Elastic text gets shorter, down to `bar.overflow.shrink_min`.
2. One module after the other changes to its shorter formats, until everything fits.
3. What still doesn't fit is cut off, see [Overflow](/docs/bar#overflow).

In the second step, the module with the lowest `priority` goes first, and goes through all of
its formats before the next one has to. Between modules with the same priority, it's the one
farthest from the outer edge of the bar. In the example that's the volume, then the battery,
then the clock.

`priority` is a whole number and `0` by default:

```yaml
- cpu: {priority: -1}     # gets shorter first
- clock: {priority: 1}    # gets shorter last
```

When there's space again, the longer formats come back. A `hover` state can show the long
text at any time:

```yaml
- battery:
    format: "{icon}"
    states:
      hover: {format: "{icon} {percent}% ({hours}h {minutes}m)"}
```

## Errors

Mistakes in a format are [config errors](/docs/configuration#errors). Examples are a
placeholder the module doesn't have, an unknown function, style or color, a table that isn't
defined, or a brace that isn't closed. `pawbar config check` lists them without starting the bar, each with its
line and often a suggestion.

Some errors only show up at runtime, like `{int(title)}` when the title isn't a number. The
module then shows `‹fmt›`, and the reason is in the log.
