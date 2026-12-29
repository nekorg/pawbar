# Examples

Here are some example configs. Packages install them to `/usr/share/doc/pawbar/examples`, or
to `/usr/share/doc/pawbar-bin/examples` for the `pawbar-bin` package. To try one, run
`pawbar --config=FOLDER/pawbar.yaml` with its folder.

All except Kovid need [effects](/docs/effects#enabling). Phosphor and Tidepool also need
[persist support](/docs/effects#persist-support), and their constant animation
[uses more power](/docs/effects#pausing-animations).

## Segments

[Floating segments](/docs/arranging#floating-segments) with a sliding [`indicator`](/docs/effects#indicator).

[![Three rounded segments. The blue highlight slides from workspace 1 to 3 and 4, then the player menu opens below the song](/shots/example-segments.webp)](/shots/example-segments.webp){target="_blank"}

[Config](https://github.com/nekorg/pawbar/tree/main/docs/examples/segments)

## Signal

A narrow black bar with green lines for the workspace and the volume. Needs the font IosevkaTerm
Nerd Font.

[![A narrow black bar. A green line follows the active workspace, the volume level appears below the volume while scrolling, the battery shows 4h 12m under the pointer, and the player menu opens](/shots/example-signal.webp)](/shots/example-signal.webp){target="_blank"}

[Config](https://github.com/nekorg/pawbar/tree/main/docs/examples/signal)

## Kovid

Kovid Goyal's bar, recreated as shown in the demo video on the
[kitty homepage](https://sw.kovidgoyal.net/kitty/). The original shows an amount of money instead
of the battery, which you can add with the [`exec` module](/docs/modules/exec) or a
[plugin](/docs/plugins). It also has a number at the right edge instead of the other workspaces. I
don't know what that number is. It could be tmux sessions, but
[I](https://github.com/kovidgoyal/kitty/issues/391#issuecomment-638320745) [doubt](https://github.com/kovidgoyal/kitty/issues/391#issuecomment-436246034) [it](https://github.com/kovidgoyal/kitty/issues/413#issuecomment-406313321).

[![A black bar with colored arrows. A click on a workspace at the right edge moves it to the left edge](/shots/example-kovid.webp)](/shots/example-kovid.webp){target="_blank"}

[Config](https://github.com/nekorg/pawbar/tree/main/docs/examples/kovid)

## Phosphor

A green tube monitor. Hold a mouse button and release it to degauss.

[![A bar that looks like a green tube monitor. Old window titles fade out slowly, the text around the pointer is twisted and colored, and the whole picture shakes after a mouse button is released](/shots/example-phosphor.webp)](/shots/example-phosphor.webp){target="_blank"}

[Config](https://github.com/nekorg/pawbar/tree/main/docs/examples/phosphor)

## Tidepool

Water with waves from the pointer, clicks and changing text.

[![A blue bar with rounded ends. Waves spread from the pointer, from two clicks and from the workspaces that change](/shots/example-tidepool.webp)](/shots/example-tidepool.webp){target="_blank"}

[Config](https://github.com/nekorg/pawbar/tree/main/docs/examples/tidepool)
