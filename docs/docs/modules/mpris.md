# Media player

`mpris` shows the title and the artist of the song or video that's playing. A left click pauses
it, and a right click opens a menu that controls all media players. It works with every program
that supports MPRIS, such as Spotify, VLC, mpv with the plugin `mpv-mpris`, and browsers.

![A playing song, and the icon without a media player](/shots/module-mpris.png)

This example shows the artist first, and hides the module when nothing is playing:

```yaml
right:
  - mpris:
      format: ""
      states:
        playing: {format: "{artists~} - {title~}"}
        paused: {format: ""}
```

## Options

| Option | Default | What it does |
|---|---|---|
| `web_covers` | `true` | downloads album covers for the menu when the player only gives a web address for them |

The server with the cover can see the IP address of the computer. `web_covers: false` only
shows covers that are stored on the computer or sent by the player.

## Placeholders

| Placeholder | Value |
|---|---|
| `{title}` | title of the song or video |
| `{artists}` | names of the artists, separated by commas |

Both are often long. With a `~`, as in `{title~}`, they get shorter when the bar is full, see
[Elastic text](/docs/format-strings#elastic-text).

## States

| State | When it's active | Default |
|---|---|---|
| `playing` | the player is playing | a pause icon with title and artists |
| `paused` | the player is paused | a play icon with title and artists |

The icon shows what a left click does. Without a media player, or while it's stopped, neither
state is active and the module shows its own `format`.

## Actions

| Action | Default binding | What it does |
|---|---|---|
| `play-pause` | `left` | pauses the player, or continues |
| `raise` | `middle` | brings the window of the player to the front, if the player supports it |
| `menu` | `right` | opens the [player menu](#player-menu) |

## Several players

The module keeps showing the same player while it's playing. When it's paused or stopped and
another one is playing, the module switches to that one. If nothing else is playing, it stays,
so that a click continues what was paused before.

A player can be pinned in the menu. The module then always shows the pinned player while it's
running, even if another one is playing. The pin is saved, and also works after a restart of
pawbar or the player.

## Player menu

![The menu with a cover, the seek bar and the buttons, and a second player below](/shots/player-menu.png)

At the top is the player from the bar. The other players are listed below it, and a click on one
of them shows it at the top.

A click on the cover or the title brings the window of the player to the front. The pin keeps the
player on the bar, see [Several players](#several-players).

Buttons that a player doesn't support are gray or missing. The buttons can also be reached with
the arrow keys or Tab, and pressed with Enter or Space.

While the seek bar is dragged, the player follows when the pointer rests or is released. Moving
the pointer up or down, away from the seek bar, makes it move at half, then a quarter,
and then a tenth of the speed. This makes it possible to find an exact second in a long video.

![The player menu opens, and the seek bar is dragged. After the pointer moves down, the position changes at half the speed](/shots/player-seek.webp)

## Example

The module has a fixed maximum length, and scrolling skips to the next or the previous track
with `playerctl`:

```yaml
middle:
  - mpris:
      states:
        playing: {format: "{title:.30} • {artists:.20}"}
        paused: {format: "{title:.30} • {artists:.20}", dim: true}
      on:
        scroll-up: {run: "playerctl previous"}
        scroll-down: {run: "playerctl next"}
```

## Defaults

```yaml
format: "󰫔"
web_covers: true
states:
  playing: { format: "{title~} • {artists~}" }
  paused: { format: "{title~} • {artists~}" }
cursor: pointer
on:
  left: play-pause
  middle: raise
  right: menu
```
