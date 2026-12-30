# Volume

`volume` shows the volume of the current audio output, the default sink of the audio server.
Scrolling on the module changes the volume, a left click mutes the output, and a right click
opens a menu with all outputs. It works with PipeWire and PulseAudio. PipeWire needs
`pipewire-pulse`. FreeBSD has neither by default, and `pkg install pulseaudio` adds PulseAudio.

![The icon at 20%, 45% and 80%, a muted output, and no connection to the audio server](/shots/module-volume.png)

This example changes the volume in smaller steps, shows the name of the output in a tooltip,
and opens a mixer on a middle click:

```yaml
right:
  - volume:
      tooltip: "{sink}"
      on:
        scroll-up: change +2
        scroll-down: change -2
        middle: {run: "pavucontrol"}
```

## Options

| Option | Default | What it does |
|---|---|---|
| `icons` | `["󰕿", "󰖀", "󰕾"]` | icons for `{icon}`, from quiet to loud |
| `available_only` | `true` | hides outputs from the [menu](#output-menu) whose port reports that nothing is plugged in |

The list of icons can have any length. The range from 0 to 100% is divided equally between
the icons. With the three default icons, the icon changes at 34% and 67%.

## Placeholders

| Placeholder | Value |
|---|---|
| `{icon}` | icon for the current volume |
| `{percent}` | volume in percent |
| `{sink}` | name of the output, such as `WH-1000XM4` |

## States

| State | When it's active | Default |
|---|---|---|
| `muted` | the output is muted | `dim: true`, `format: "󰖁MUTED"` |
| `disconnected` | there is no connection to the audio server | `dim: true`, `format: "󰖁"` |

pawbar can be started before the audio server, and reconnects by itself when the server is
restarted.

## Actions

| Action | Default binding | What it does |
|---|---|---|
| `change` | `scroll-up` with `+5`, `scroll-down` with `-5` | changes the volume, or sets it to a value |
| `toggle-mute` | `left` | mutes the output, or unmutes it |
| `menu` | `right` | opens the [output menu](#output-menu) |

`change` takes a number in percent. With a sign, it raises or lowers the volume by that much.
Without a sign, it sets the volume to that value:

| Binding | What it does |
|---|---|
| `scroll-up: change +2` | raises the volume by 2% |
| `scroll-down: change -2` | lowers the volume by 2% |
| `middle: change 50` | sets the volume to 50% |

`change` keeps the volume between 0 and 100%. Another program can set a higher volume, and the
module shows it as it is, for example as 130%. The next `change` then brings it back to 100% or
less. Changing the volume doesn't unmute the output.

On a touchpad, the volume follows the fingers instead of changing in steps. `smooth` under
[`bar.scroll`](/docs/mouse#scroll) turns this off.

If [effects](/docs/effects) are turned on, the background of the module is filled up to the
current volume while the pointer is over it, and for a moment after the volume changes. This
is the `meter` effect, and `effects: {meter: false}` in the entry removes it.

## Output menu

The menu lists the audio outputs with their volume. The current output is marked, and a click
on another one switches to it:

![The menu with a speaker, a monitor and headphones](/shots/volume-menu.png)

The menu is updated while it's open, for example when headphones are connected or another
program changes the volume.

A click sets the default sink. Streams that are already playing move to it with
`pipewire-pulse`. With PulseAudio, they can stay on the old output.

The names in the menu and in `{sink}` are the property `node.nick` of PipeWire, which is usually
the name of the monitor, `Speaker`, or the name of the Bluetooth device. PulseAudio doesn't have
it. The description of the sink is used there, without the name of the sound card at the start.

`available_only: true` hides outputs whose ports all report that nothing is plugged in, such as
unused HDMI and DisplayPort outputs. Outputs without jack detection, such as built-in speakers
and USB sound cards, and virtual sinks don't report this and are always listed. So is the current
output. If every output would be hidden, all of them are listed.

## Examples

The number is only shown while the pointer is over the module, and a muted output only shows
its icon:

```yaml
right:
  - volume:
      format: "{icon}"
      states:
        muted: {format: "󰖁"}
        hover: {format: "{icon}{percent}%"}
```

A volume above 100% is shown in the warning color:

```yaml
right:
  - volume:
      states:
        loud: {when: "percent > 100", fg: "@warning"}
```

## Defaults

```yaml
format: "{icon}{percent}%"
icons: ["󰕿", "󰖀", "󰕾"]
available_only: true
states:
  muted: { dim: true, format: "󰖁MUTED" }
  disconnected: { dim: true, format: "󰖁" }
on:
  left: toggle-mute
  right: menu
  scroll-up: change +5
  scroll-down: change -5
```
