# Exec

`exec` runs a command and shows what it prints. The command can run again and again, only once,
or all the time. Scripts for the `custom` module of waybar also work.

This example shows how long the computer has been running, and updates it every minute:

```yaml
right:
  - exec:
      command: "uptime -p"
      tick: 1m
```

## Options

| Option | Default | What it does |
|---|---|---|
| `command` | required | the command to run |
| `tick` | `5s` | time between two runs; with `0`, the command only runs once |
| `continuous` | `false` | runs the command [all the time](#continuous-commands), and shows each new line |
| `timeout` | `10s` | stops the command when it takes longer; `0` for no limit. It isn't used with `continuous` |
| `json` | `false` | reads the output as [JSON](#json) |

`command` can be written in two ways:

| `command` | How it's run |
|---|---|
| text, such as `"uptime -p"` | with `sh -c`, so pipes, variables, `$()` and `~` work |
| a list, such as `[cat, /proc/loadavg]` | directly, without a shell |

The command also runs when pawbar starts and after the computer wakes up. If it's still running
when the next run is due, that run is skipped.

The module shows the last line of the output that isn't empty. Everything that the command
writes to stderr goes to the log of pawbar.

## Placeholders

| Placeholder | Value |
|---|---|
| `{output}` | the line that the command printed; with `json`, the field `text` |
| `{tooltip}` | the field `tooltip` with `json`, and empty otherwise |
| `{text}`, `{alt}`, `{class}`, `{percentage}` | the fields with the same names, only with `json` |

With `json`, any other field of the output is also a placeholder with its name.

## States

| State | When it's active | Default |
|---|---|---|
| `failed` | the last run ended with an error, took longer than `timeout`, or printed invalid JSON | `fg: "@urgent"` |
| `empty` | the output is empty | `format: ""` |

## Actions

| Action | Default binding | What it does |
|---|---|---|
| `refresh` | | runs the command now; a continuous command is restarted |

## Continuous commands

With `continuous: true`, the command keeps running, and every line it prints replaces the
previous one. This is for programs that report changes by themselves:

```yaml
middle:
  - exec:
      command: "playerctl --follow metadata --format '{{ artist }} - {{ title }}'"
      continuous: true
```

If the command exits, it's restarted after 1 second. The delay doubles each time it exits again,
up to 30 seconds, and is reset once the command has been running for 30 seconds.

Many programs buffer their output when stdout is a pipe instead of a terminal, and only write it
once the buffer is full. The module then stays empty until that happens. The command has to
flush its output after each line, which these options do:

| Program | |
|---|---|
| Python | `python -u` |
| grep | `grep --line-buffered` |
| sed | `sed -u` |
| most others | `stdbuf -oL` before the command |

## JSON

With `json: true`, each line of the output is a JSON object. Its fields are the placeholders of
the module:

```json
{"text": "3 updates", "tooltip": "kitty, linux, mesa", "class": "few"}
```

These fields have the same names as in the `custom` module of waybar with
`"return-type": "json"`, so scripts for waybar work without changes. The names of the options
are different:

| waybar | `exec` |
|---|---|
| `"exec": "script.sh"` | `command: "script.sh"` |
| `"interval": 30` | `tick: 30s` |
| `"interval": "once"` | `tick: 0` |
| no `interval`, for a script that keeps running | `continuous: true` |
| `"return-type": "json"` | `json: true` |

waybar uses `class` for its style sheet. In pawbar, a [data
state](/docs/styling#data-states) does that:

```yaml
right:
  - exec:
      command: "~/.local/bin/updates.sh"
      tick: 30m
      json: true
      states:
        many: {when: "class == 'many'", fg: "@warning"}
```

`tooltip` is shown as the [tooltip](/docs/mouse#tooltips) of the module.

## Stopping the command

A command is stopped when it takes longer than `timeout`, when its entry in the config changes,
when `refresh` restarts it, and when pawbar quits.

Each run has its own process group, and the signals go to the whole group, so child processes
in the background are stopped too. The group gets a SIGTERM, and a SIGKILL if it's still running 2
seconds later.

Up to 64 KiB of stdout are read in each run. With `continuous`, that's the limit for one line.

## Examples

Only the average load is taken from the output, and a click updates it:

```yaml
right:
  - exec:
      command: [cat, /proc/loadavg]
      format: "{sub(output, ` .*`, '')}"
      on:
        left: refresh
```

A command that takes long only runs after a click:

```yaml
right:
  - exec:
      command: "checkupdates | wc -l"
      tick: 0
      timeout: 1m
      format: "{output} updates"
      on:
        left: refresh
```

## Defaults

```yaml
format: "{output}"
tooltip: { format: "{tooltip}" }
tick: 5s
continuous: false
timeout: 10s
json: false
states:
  failed: { fg: "@urgent" }
  empty: { format: "" }
```
