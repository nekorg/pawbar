# Modules

A module shows one thing on the bar, such as the time, the volume or the workspaces. It's
put on the bar by adding its name to `left`, `middle` or `right`:

```yaml
left:
  - ws
  - window
right:
  - volume
  - battery
  - clock: "{time:%H:%M}"
```

[Arranging modules](/docs/arranging) explains these lists. This page lists all modules, and
each of them has its own page with its options and examples.

## System

| Module | What it shows |
|---|---|
| [`battery`](/docs/modules/battery) | charge of the battery, and the time until it's full or empty |
| [`cpu`](/docs/modules/cpu) | CPU usage |
| [`ram`](/docs/modules/ram) | memory usage |
| [`disk`](/docs/modules/disk) | used and free space of a file system |
| [`powerprofiles`](/docs/modules/powerprofiles) | the active power profile, with a menu to change it |
| [`idleinhibitor`](/docs/modules/idleinhibitor) | a button that keeps the system awake |
| [`sessioncontrols`](/docs/modules/sessioncontrols) | a menu to reboot, power off, suspend and log out |

## Sound and screen

| Module | What it shows |
|---|---|
| [`volume`](/docs/modules/volume) | volume of the audio output, with a menu to change the output |
| [`mpris`](/docs/modules/mpris) | the song or video that's playing, with a menu to control all media players |
| [`backlight`](/docs/modules/backlight) | brightness of the monitor, including external ones |

## Network

| Module | What it shows |
|---|---|
| [`wifi`](/docs/modules/wifi) | signal strength and name of the Wi-Fi network |
| [`net`](/docs/modules/net) | download and upload speed |
| [`bluetooth`](/docs/modules/bluetooth) | whether Bluetooth is on, and the connected device |

## Windows and programs

| Module | What it shows |
|---|---|
| [`ws`](/docs/modules/ws) | workspaces, on Hyprland, sway and i3 |
| [`window`](/docs/modules/window) | title of the current window, on Hyprland, sway and i3 |
| [`tray`](/docs/modules/tray) | tray icons of running programs, with their menus |

## Other

| Module | What it shows |
|---|---|
| [`clock`](/docs/modules/clock) | date and time, with a calendar |
| [`locale`](/docs/modules/locale) | language and region of the system |
| [`exec`](/docs/modules/exec) | output of a command or script |

Some modules need a service such as upower or NetworkManager.
[Optional dependencies](/docs/install#optional-dependencies) lists them.

For anything that isn't on this page, there are [plugins](/docs/plugins). `exec` is enough
for a script that prints some text, including scripts written for the `custom` module of
waybar.

## Module pages

The page of each module has these sections, if the module has something to list there:

| Section | What it lists |
|---|---|
| Options | keys that only this module has, with their defaults |
| Placeholders | values for the `format` of the module, such as `{percent}`. They also work in [tooltips](/docs/mouse#tooltips) and in the [conditions of states](/docs/styling#data-states) |
| States | [states](/docs/styling#states) that the module turns on by itself, such as `muted` |
| Actions | names for [mouse bindings](/docs/mouse#on-bindings), such as `toggle-mute` |
| Defaults | the complete defaults of the module, also printed by `pawbar config defaults` followed by its name |

## Keys of every module

These keys work on every module and aren't repeated on the module pages:

| Key | What it does |
|---|---|
| `format` | the text of the module, as a [format string](/docs/format-strings) |
| `fg`, `bg`, `bold`, `padding` and other [style keys](/docs/styling#style-keys) | how the module looks |
| `states` | changes to the look while something is the case, see [States](/docs/styling#states) |
| `on` | what a click or scrolling does, see [Bindings](/docs/mouse#on-bindings) |
| `tooltip` | text that appears under the pointer, see [Tooltips](/docs/mouse#tooltips) |
| `effects` | [effects](/docs/effects) over the module |
| `priority` | which modules get shorter first when the bar is full, see [Overflow](/docs/bar#overflow) |

[All options](/docs/options#module-entries) has the complete list.

## Modules that can't start

If a module can't get its data when it starts, the bar shows its name in red with a warning
sign. This happens with `battery` on a computer without a battery, for example. The reason is
in the log of pawbar, and the other modules work as usual.

pawbar tries again when the config file is saved, or when pawbar is restarted.
