# Wi-Fi

`wifi` shows the signal strength of the Wi-Fi network as an icon. It can also show the name of
the network. The data comes from NetworkManager, or from
the kernel on FreeBSD.

![The icons from a weak to a strong signal, and the icon without a connection](/shots/module-wifi.png)

This example shows the name of the network after the icon, and the signal strength in a
tooltip:

```yaml
right:
  - wifi:
      format: "{icon} {ssid}"
      tooltip: "{interface}: {percent}%"
```

## Options

| Option | Default | What it does |
|---|---|---|
| `interface` | `auto` | [which Wi-Fi adapter](#adapter) is shown: `auto`, or a name such as `wlan0` |
| `tick` | `5s` | how often the signal strength is read |
| `icons` | 5 icons | icons for `{icon}`, from a weak to a strong signal |

The list of icons can have any length. The range from 0 to 100% is divided equally between the
icons. With the five default icons, the icon changes at 20%, 40%, 60% and 80%.

`tick` only affects the signal strength. Changes to the connection arrive as events from
NetworkManager or the kernel, and are shown immediately.

### Adapter

| `interface` | What the module shows |
|---|---|
| `auto` | the adapter that is connected, or the first one if none is |
| `wlan0` | the adapter with this name |
| `wl*` | the same as `auto`, but only among the adapters whose name matches the pattern |

If several adapters are connected, the module stays with the one it already shows. `nmcli device`
lists the names of the adapters, and so does `ifconfig -l` on FreeBSD.

An adapter can be plugged in while the bar is running. Until there is one, the module is in the
state `disconnected`.

## Placeholders

| Placeholder | Value |
|---|---|
| `{icon}` | icon for the current signal strength |
| `{ssid}` | name of the network |
| `{interface}` | name of the adapter, such as `wlan0` |
| `{percent}` | signal strength in percent |

## States

| State | When it's active | Default |
|---|---|---|
| `disconnected` | the adapter has no active access point, or there is no adapter | `dim: true`, `format: "󰤭"` |

## Examples

A click shows or hides the name of the network, with a [user
state](/docs/styling#user-states):

```yaml
right:
  - wifi:
      states:
        name: {format: "{icon} {ssid}"}
      on:
        left: {set: name}
```

A weak signal is shown in the warning color:

```yaml
right:
  - wifi:
      states:
        weak: {when: "percent < 30 && !states.disconnected", fg: "@warning"}
```

## Defaults

```yaml
format: "{icon}"
tick: 5s
interface: auto
icons: ["󰤯", "󰤟", "󰤢", "󰤥", "󰤨"]
states:
  disconnected: { dim: true, format: "󰤭" }
```
