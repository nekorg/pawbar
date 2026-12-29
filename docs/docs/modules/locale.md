# Locale

`locale` shows the language and region of the system, such as `en-US`. It doesn't show the
keyboard layout.

```yaml
right:
  - locale
```

The value comes from the environment variables that pawbar was started with. The first one of
`LC_ALL`, `LC_MESSAGES` and `LANG` that isn't empty is used. If `LANGUAGE` is also set, its
first language is shown instead.

The module is empty if the locale is `C` or `POSIX`, or if none of the variables is set.

## Options

| Option | Default | What it does |
|---|---|---|
| `tick` | `7s` | time between updates |

The variables of a running program don't change, so a different locale is only shown after
pawbar has been restarted.

## Placeholders

| Placeholder | Value |
|---|---|
| `{locale}` | language and region, or only the language if there's no region |

## Example

Only the language is shown, in capital letters:

```yaml
right:
  - locale: "{upper(sub(locale, '-.*', ''))}"
```

## Defaults

```yaml
format: "{locale}"
tick: 7s
```
