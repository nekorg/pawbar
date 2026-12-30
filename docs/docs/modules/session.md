# Session menu

`session` is a button with a menu to reboot, power off, suspend and log out. The menu
opens with a right click.

![The session menu](/shots/session-menu.png)

This example opens the menu with a left click too:

```yaml
right:
  - session:
      on:
        left: menu
```

The module has no options, placeholders or states.

## Actions

| Action | Default binding | What it does |
|---|---|---|
| `menu` | `right` | opens the session menu |

## Menu entries

The menu has the entries Reboot, Poweroff, Suspend and Logout. Logout ends the session with all
its programs. An entry runs as soon as it's clicked, without asking first. The requests go to
logind, which can ask for a password, for example when another user is logged in.

Logout uses the session in the variable `XDG_SESSION_ID`. If the variable isn't set, for example
in a systemd user service, logind chooses the graphical session of the user.

On FreeBSD, the menu runs `shutdown` and `acpiconf` instead, for which the user has to be in the group
`operator`. Logout only works on Hyprland and sway there.

There's no entry to lock the screen. A mouse binding can do that instead.

## Example

A left click locks the screen, and a right click opens the menu:

```yaml
right:
  - session:
      on:
        left: {run: "loginctl lock-session"}
```

`loginctl lock-session` needs a program that locks the screen when logind asks for it, such as
hypridle or swayidle.

## Defaults

```yaml
format: ""
on:
  right: menu
```
