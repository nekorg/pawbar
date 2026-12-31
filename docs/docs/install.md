# Install

Latest release: `v%PAWBAR_VERSION%`, for Linux on x86_64 and aarch64, and FreeBSD on x86_64.

| System | |
|---|---|
| Arch Linux | [AUR](#arch-linux) |
| Debian, Ubuntu | [apt repository](#debian-ubuntu) |
| Fedora | [COPR](#fedora) |
| openSUSE | [`.rpm`](#opensuse) |
| Nix, home-manager | [flake](#nix) |
| FreeBSD | [tarball](#freebsd) |
| Others | [tarball](#prebuilt-binary), [source](#from-source) |

The prebuilt binary, the `.deb` and the `.rpm` need glibc 2.35 or newer, which
Ubuntu 22.04, Debian 12 and later versions have. Only the AUR and COPR packages
depend on kitty.

## Arch Linux

| Package | |
|---|---|
| `pawbar` | built from the signed release tag |
| `pawbar-bin` | the prebuilt binary |

```sh
yay -S pawbar
```

## Debian, Ubuntu

The latest release on GitHub is also an apt repository. These commands add its key and address, and
install pawbar:

```sh
sudo curl -L https://codelif.in/codelif.asc -o /etc/apt/keyrings/pawbar.asc
echo "deb [signed-by=/etc/apt/keyrings/pawbar.asc] https://github.com/nekorg/pawbar/releases/latest/download ./" | sudo tee /etc/apt/sources.list.d/pawbar.list
sudo apt update
sudo apt install pawbar
```

Debian 13 and Ubuntu before 26.04 ship a kitty older than 0.42.2, as is
tradition. [kitty's own binary](https://sw.kovidgoyal.net/kitty/binary/) works
there.

## Fedora

[COPR](https://copr.fedorainfracloud.org/coprs/g/nekorg/pawbar/) has packages for Fedora 43 and newer.

```sh
sudo dnf copr enable @nekorg/pawbar
sudo dnf install pawbar
```

## openSUSE

```sh
curl -LO https://github.com/nekorg/pawbar/releases/download/v%PAWBAR_VERSION%/pawbar-%PAWBAR_VERSION%-1.$(uname -m).rpm
sudo zypper install ./pawbar-%PAWBAR_VERSION%-1.$(uname -m).rpm
```

## FreeBSD

These commands need root, and work on FreeBSD 14 and 15:

```sh
pkg install kitty
fetch -o - https://github.com/nekorg/pawbar/releases/download/v%PAWBAR_VERSION%/pawbar-v%PAWBAR_VERSION%-freebsd-amd64.tar.gz | tar xz
install pawbar-v%PAWBAR_VERSION%-freebsd-amd64/pawbar /usr/local/bin/
```

FreeBSD doesn't start a D-Bus session on its own, and [`tray`](/docs/modules/tray) and
[`mpris`](/docs/modules/mpris) need one. `dbus-run-session` starts it together with the compositor:

```sh
dbus-run-session sway
```

[Compatibility](/docs/compatibility#freebsd) lists the modules that are different on FreeBSD.
For [effects](/docs/effects), install `slang`.

## Prebuilt binary

```sh
curl -L https://github.com/nekorg/pawbar/releases/download/v%PAWBAR_VERSION%/pawbar-v%PAWBAR_VERSION%-linux-$(uname -m).tar.gz | tar xz
sudo install pawbar-v%PAWBAR_VERSION%-linux-$(uname -m)/pawbar /usr/local/bin/
```

The tarball also has the man page and the [example configs](/docs/examples).

## From source

Requires Go 1.25.6+, cargo, make and a C compiler.

```sh
git clone https://github.com/nekorg/pawbar.git
cd pawbar
make
sudo make install
```

| Command | |
|---|---|
| `make PREFIX=~/.local install` | installs to `~/.local/bin` instead of `/usr/local/bin` |
| `sudo make uninstall` | removes the binary and the man page, keeps `~/.config/pawbar` |

On FreeBSD, `pkg install git gmake go rust` installs what the build requires, and the command is
`gmake` instead of `make`.

## Nix

```sh
nix run github:nekorg/pawbar
```

The flake has a package, an overlay and a home-manager module, for
`x86_64-linux` and `aarch64-linux`. kitty is not included, since nixpkgs' copy
would add 600 MiB to the closure. pawbar uses the one on `PATH`, and
`pawbar version` prints which one that is.

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    pawbar.url = "github:nekorg/pawbar";
  };
}
```

| Output | |
|---|---|
| `pawbar.packages.${system}.default` | the package |
| `pawbar.overlays.default` | adds `pkgs.pawbar` |
| `pawbar.homeModules.default` | the home-manager module |

### Binary cache

CI pushes every commit on main and every release to `nekorg.cachix.org`. `nix
run` offers to use it. `nixConfig` from a flake's inputs is ignored, so a system
flake has to list it:

```nix
nix.settings = {
  extra-substituters = [ "https://nekorg.cachix.org" ];
  extra-trusted-public-keys = [ "nekorg.cachix.org-1:NwvZ37gVje3uvbdAXdK5w/G6Jx60wiX5iBLpdAyLo7g=" ];
};
```

The cache only has builds against the flake's own nixpkgs. With
`pawbar.inputs.nixpkgs.follows`, pawbar is built locally, and that nixpkgs needs
Go 1.25.6+.

### home-manager

```nix
{
  imports = [ pawbar.homeModules.default ];

  programs.pawbar = {
    enable = true;
    systemd.enable = true;
    settings = {
      left = [ "ws" "window" ];
      middle = [ "clock" ];
      right = [ "volume" "battery" ];
    };
    effects.ripple = ./ripple.slang;
  };
}
```

Options under `programs.pawbar`:

| Option | Default | |
|---|---|---|
| `enable` | `false` | installs pawbar |
| `package` | the flake's | package to install and run |
| `settings` | `{ }` | written to `~/.config/pawbar/pawbar.yaml`, see [Configuration](/docs/configuration) |
| `effects` | `{ }` | `.slang` files or source by name, written to `~/.config/pawbar/effects/<name>.slang` |
| `extraArgs` | `[ ]` | flags for the service's `pawbar run`, e.g. `[ "--log-level=debug" ]` |
| `systemd.enable` | `false` | user service that starts pawbar with the session |
| `systemd.target` | `"graphical-session.target"` | target that starts and stops the service |

- With `settings` empty, home-manager writes no file, and a hand-written `pawbar.yaml`
  stays in place. pawbar writes the example config if there is none, so delete that file
  before you fill in `settings`.
- `home-manager switch` hot reloads the bar.
- [Effects](/docs/effects) need `pkgs.shader-slang` in `home.packages`.
- The service looks for kitty on the systemd user manager's `PATH`. Outside
  NixOS that doesn't include `~/.nix-profile/bin`. Run
  `systemctl --user import-environment PATH` from the compositor before the
  target starts.

## Optional dependencies

| Package | Used by |
|---|---|
| `slangc` (`shader-slang`) | [effects](/docs/effects) |
| upower | [`battery`](/docs/modules/battery), which also works without it |
| NetworkManager | [`wifi`](/docs/modules/wifi) on Linux |
| bluez | [`bluetooth`](/docs/modules/bluetooth) |
| pipewire-pulse or pulseaudio | [`volume`](/docs/modules/volume) |
| power-profiles-daemon | [`powerprofiles`](/docs/modules/powerprofiles) |
| xdg-desktop-portal | [`awake`](/docs/modules/awake) |
| ddcutil | [`backlight`](/docs/modules/backlight#permissions), for its udev rules on external monitors |
| libnotify | warnings about effects |

## Verifying a download

Releases are signed with
`E676 2761 4BDD A9C0 1076  F211 F558 B2A2 512E 1295`:

```sh
gpg --locate-keys harsh@codelif.in
```

The key is also on
[keys.openpgp.org](https://keys.openpgp.org/search?q=E67627614BDDA9C01076F211F558B2A2512E1295)
and [GitHub](https://github.com/codelif.gpg).

`SHA256SUMS` covers the tarballs, the `.deb` and the `.rpm`:

```sh
curl -L --remote-name-all https://github.com/nekorg/pawbar/releases/download/v%PAWBAR_VERSION%/SHA256SUMS{,.asc}
gpg --verify SHA256SUMS.asc SHA256SUMS
sha256sum -c --ignore-missing SHA256SUMS
```

The `.rpm` is also signed itself:

```sh
gpg --export --armor E67627614BDDA9C01076F211F558B2A2512E1295 > pawbar.asc
sudo rpm --import pawbar.asc
rpm -K pawbar-*.rpm
```

Tarballs and `.deb` files have a build attestation from CI:

```sh
gh attestation verify pawbar-v%PAWBAR_VERSION%-linux-$(uname -m).tar.gz --repo nekorg/pawbar
```
