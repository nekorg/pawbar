# How it works

This page covers the processes of pawbar, the panels opened in advance for menus, and how text is
rendered. The related settings are `bar.kitty`, `target` and `max` in `bar.menus`, and `bar.text`.

## Processes and memory

pawbar starts a kitty process of its own, separate from your terminal windows. Bars, menus and
tooltips are kitty panels in this process. A panel is a window without borders, which is placed with the
layer-shell protocol on Wayland and as a dock window on X11. With one monitor and one plugin, the
processes are:

```
pawbar
├── kitty
│   ├── kitten
│   ├── pawbar-hold    bar
│   ├── pawbar-hold    click catcher
│   ├── pawbar-hold    menu panel
│   └── pawbar-hold    menu panel
└── my-plugin          plugin
```

| Process | Purpose |
|---|---|
| `pawbar` | runs the modules and draws all bars, menus and tooltips |
| `kitty` | displays the panels |
| `kitten` | helper process, started by kitty |
| `pawbar-hold` | placeholder program, one per panel. A kitty window closes when its program exits, so this one runs until the panel is closed. It uses about 10 kB of memory |
| `my-plugin` | a [plugin](/docs/plugins). Each plugin entry in the config is a separate process |

The click catcher is an invisible panel that covers the monitor while a menu is open. A click on it
closes the menu. There is one per monitor with a bar.

With one monitor, memory usage (PSS) on my laptop is 36 MB for `pawbar` and 72 MB for `kitty`, not
including GPU memory. Each additional panel adds a few megabytes to `kitty`.

If the panel of a bar closes unexpectedly, it's reopened after 1 second. The delay doubles with each
failure, up to 30 seconds. After 10 failures in a row, it's only reopened when a monitor is connected
or the config changes.

### kitty settings {#kitty-settings}

`bar.kitty` sets the options of this kitty process. Terminal windows aren't affected.

```yaml
bar:
  kitty:
    config: ~/.config/pawbar/kitty.conf
    overrides: ["font_size=14"]
```

| Key | Default | What it does |
|---|---|---|
| `config` | `inherit` | `inherit` uses your `kitty.conf` with its font and colors, `none` uses kitty's built-in defaults, and a path uses another file |
| `overrides` | none | list of kitty settings, applied on top of the config |
| `command` | `kitty` | command or path of the kitty binary |

These settings apply to all bars, menus and tooltips, because all panels are in the same kitty
process. They can't be set per monitor. Some kitty settings are set by pawbar, such as a font size of
12 and no window margins. `overrides` takes precedence over them, except for `auto_reload_config`, and
`custom_shaders` while [effects](/docs/effects#enabling) are on.

Changes to `bar.kitty` need a restart of pawbar. Changes to `kitty.conf` are applied when the file is
saved.

### Menu panels {#menu-panels}

Opening a new panel causes a noticeable delay. To avoid it, some panels are opened in advance and
stay hidden until a menu or tooltip is shown. When the menu is closed, its panel is hidden again and
reused.

```yaml
bar:
  menus:
    target: 2
    max: 4
```

| Key | Default | What it does |
|---|---|---|
| `target` | `2` | number of panels per monitor. Two are enough for a menu and a submenu |
| `max` | `target` + monitors - 1 | maximum number of panels on all monitors together, including the ones in use |

A panel is bound to the monitor it was opened on. The monitor with the pointer, or with the last
opened menu, comes first and has up to `target` panels. The remaining ones are distributed over the
other monitors, one at a time. For two monitors and `target: 2`:

| `max` | Monitor with the pointer | Other monitor |
|---|---|---|
| `0` | 0 | 0 |
| `1` | 1 | 0 |
| `2` | 2 | 0 |
| `3` (default) | 2 | 1 |
| `4` or more | 2 | 2 |

The distribution is updated when the pointer enters the bar on another monitor.

`max: 0` turns this off, which reduces memory usage. Menus still work, but open more slowly. Changes to
`target` and `max` need a restart of pawbar.

On some Intel GPUs, opening a menu can crash kitty, see
[Troubleshooting](/docs/faq#kitty-crashes-when-a-menu-opens).

## Complex scripts

In a terminal, the width of a character is always a whole number of cells. This doesn't work for
scripts such as Devanagari or Arabic, where characters are joined, stacked or reordered, and the width
of a word depends on the combination. Many marks in these scripts have a width of zero cells in a
terminal, although they take up space. For example, `विकिपीडिया` is 5 cells wide in kitty 0.51.1.
With cells of 16 pixels, that's 80 pixels for a word with a width of 138 pixels, so the characters
overlap. From kitty 1.0, vowel signs like these have a width of their own, but joined consonants still
don't.

This is a deliberate limit in kitty. All cells have the same size and are rendered in parallel on the
GPU for performance, and
[complex scripts aren't possible with this design](https://github.com/kovidgoyal/kitty/issues/3701#issuecomment-858218154).

On the bar, text in these scripts is rendered by pawbar and displayed as an image, with the size and
baseline of the terminal font. In this picture, the first row is rendered by pawbar and the second row
by kitty:

![The word Wikipedia in Hindi, Arabic, Thai, Tamil and Bengali. In the second row, the characters overlap or have gaps between them](/shots/complex-scripts.png)

The scripts are Devanagari, Bengali, Gurmukhi, Gujarati, Oriya, Tamil, Telugu, Kannada, Malayalam,
Sinhala, Thai, Lao, Khmer, Myanmar, Tibetan, Arabic, Hebrew, Syriac and Thaana. Colors, underlines,
clicks and [effects](/docs/effects) work the same as for other text. Text that is too long for the
bar is only cut between grapheme clusters, so a vowel sign is never separated from its consonant.

Text in menus and tooltips is rendered by kitty, so these scripts have the same problems there as in a
terminal window.

### Fonts for a script {#script-fonts}

The default is the Noto font of the script, for example Noto Sans Devanagari. If it isn't installed,
any other installed font with the charaters is used. `symbol_map` in `kitty.conf` sets a different
font, for example Lohit Devanagari for Hindi:

```
symbol_map U+0900-U+097F Lohit Devanagari
```

### Text rendered by pawbar {#rasterize}

kitty can only place text at whole cells. Text at other positions, for example after a padding of
`3px`, is therefore also rendered by pawbar. `bar.text.rasterize` sets which text this applies to.
Each value includes the ones above it:

| Value | Rendered by pawbar |
|---|---|
| `false` | nothing |
| `complex` | the scripts listed above |
| `layout` (default) | also icons with a width of two cells, modules with their own [font](/docs/styling#font), and text that doesn't start at a whole cell because of [lengths in pixels](/docs/bar#lengths-and-boxes) |
| `full` | all text |

```yaml
bar:
  text:
    rasterize: complex
```

With `false` and `complex`, horizontal lengths in pixels are rounded up to whole cells, and `font` on a
module has no effect. Text with a [`text_size`](/docs/styling#text-size) is always rendered by kitty.

### Baseline {#baseline}

The size and baseline of this text are read from kitty. If that fails, they are calculated from the
font, and the text can be a pixel too high or too low. `baseline_nudge` moves it by a number of
pixels, from `-64` to `64`. Negative numbers move it up:

```yaml
bar:
  text:
    baseline_nudge: -1
```
