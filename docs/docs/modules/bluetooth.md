# Bluetooth

`bluetooth` shows whether Bluetooth is on and a device is connected. The module is hidden while
no device is connected. The data comes from bluez, so the module only
works on Linux.

![The icon with a connected device, and with Bluetooth turned off](/shots/module-bluetooth.png)

This example also shows the name of the device:

```yaml
right:
  - bluetooth: "󰂱 {device}"
```

## Placeholders

| Placeholder | Value |
|---|---|
| `{device}` | name of the connected device, such as `WH-1000XM4` |

If several devices are connected, the module shows the one that was connected last. When pawbar
starts, or when that device disconnects, it's the first one by name.

## States

| State | When it's active | Default |
|---|---|---|
| `disconnected` | Bluetooth is on, but no device is connected | `format: ""` |
| `off` | Bluetooth is off | `dim: true`, `format: "󰂲"` |

The module has no options and no actions. [Mouse bindings](/docs/mouse#on-bindings) can run a
command instead.

## Examples

The icon stays visible when no device is connected, and a tooltip has the name of the device:

```yaml
right:
  - bluetooth:
      tooltip: "{device}"
      states:
        disconnected: {format: "󰂱", dim: true}
```

A left click opens a device manager, and a middle click turns Bluetooth on or off:

```yaml
right:
  - bluetooth:
      on:
        left: {run: "blueman-manager"}
        middle: {run: "rfkill toggle bluetooth"}
```

## Defaults

```yaml
format: "󰂱"
states:
  disconnected: { format: "" }
  off: { dim: true, format: "󰂲" }
```
