---
next:
  text: 'Compatibility'
  link: '/docs/compatibility'
---
# Getting started

pawbar is a status bar where every surface is a kitty window: the bar, the
tray menus, the calendar, the tooltips. One pawbar process drives all of
them through one kitty instance, so you get real fonts, real graphics and
shader effects without a single line of GTK. Nobody had to die for this,
but a couple of terminal escape codes came close.

## Requirements

| what | version | needed for |
|---|---|---|
| kitty | 0.42.2+ | everything, see [compatibility](/docs/compatibility) for what needs newer |
| glibc | 2.35+ | the prebuilt binaries |
| harfbuzz, freetype, fontconfig | any recent | text shaping |
| `slangc` | any recent | shader effects (optional) |
| `i2c-dev` | | DDC brightness on external monitors (optional, see [`backlight`](/docs/modules#permissions)) |

Modules talk to whatever already runs on your system: upower for
`battery`, NetworkManager for `wifi`, bluez for `bluetooth`, pipewire or
pulseaudio for `volume`, and so on. A module whose daemon is missing shows
an error chip and the rest of the bar carries on.

## Install

### Arch Linux

Two packages on the AUR: `pawbar` builds the release from its signed tag,
`pawbar-bin` takes the prebuilt tarball and checks its signature.

```sh
yay -S pawbar   # or pawbar-bin
```

The daemons modules talk to, and `slangc` for effects, are optional
dependencies; pacman lists them after the install.

### Nix

```sh
nix run github:nekorg/pawbar
```

The flake also has an overlay, a NixOS module and a home-manager module
that writes your config and starts the bar with your session. kitty isn't
included. All of it, plus the binary cache, is on the [Nix page](/docs/nix).

### Debian, Ubuntu, Fedora, openSUSE

Every release has a `.deb` and an `.rpm` around the prebuilt binary, for
x86_64 and aarch64, glibc 2.35 and up.

```sh
V=%PAWBAR_VERSION%
# debian, ubuntu
curl -LO https://github.com/nekorg/pawbar/releases/download/$V/pawbar_${V#v}-1_$(dpkg --print-architecture).deb
sudo apt install ./pawbar_${V#v}-1_*.deb
# fedora, opensuse (zypper install there)
curl -LO https://github.com/nekorg/pawbar/releases/download/$V/pawbar-${V#v}-1.$(uname -m).rpm
sudo dnf install ./pawbar-${V#v}-1.*.rpm
```

kitty is only suggested: Debian 13 and Ubuntu before 26.04 ship one older
than 0.42.2, so get kitty from [its site](https://sw.kovidgoyal.net/kitty/binary/)
there. The packages are signed with the maintainer's key. For the `.rpm`:

```sh
gpg --locate-keys harsh@codelif.in
gpg --export --armor E67627614BDDA9C01076F211F558B2A2512E1295 > pawbar.asc
sudo rpm --import pawbar.asc
rpm -K pawbar-${V#v}-1.*.rpm   # digests signatures OK
```

The `.deb` carries a debsigs signature, which `debsig-verify` checks once it
has a policy for signing subkey `808E666A17023046`; see `debsig-verify(1)`.
Both are also in `SHA256SUMS`, see [verifying](#verifying).

### Prebuilt

Every release ships binaries for x86_64 and aarch64, built against glibc
2.35. That is Ubuntu 22.04, Debian 12 and anything newer, the same floor
kitty's own binaries set, so if kitty runs, pawbar runs.

```sh
V=%PAWBAR_VERSION% A=$(uname -m)
curl -LO https://github.com/nekorg/pawbar/releases/download/$V/pawbar-$V-linux-$A.tar.gz
tar xf pawbar-$V-linux-$A.tar.gz && cd pawbar-$V-linux-$A
sudo install pawbar /usr/local/bin/
mkdir -p ~/.config/pawbar && cp -n pawbar.yaml ~/.config/pawbar/   # skips if you have one
```

#### Verifying

Checksums, the checksums signed with the maintainer's key, and a build
attestation tying each file to the CI run that made it:

```sh
curl -L --remote-name-all https://github.com/nekorg/pawbar/releases/download/$V/SHA256SUMS{,.asc}
sha256sum -c --ignore-missing SHA256SUMS
gpg --locate-keys harsh@codelif.in
gpg --verify SHA256SUMS.asc SHA256SUMS
gh attestation verify pawbar-$V-linux-$A.tar.gz --repo nekorg/pawbar
```

The key is `E676 2761 4BDD A9C0 1076  F211 F558 B2A2 512E 1295`. No WKD where
you are? `curl -s https://github.com/codelif.gpg | gpg --import`, or
`gpg --keyserver hkps://keys.openpgp.org --recv-keys E67627614BDDA9C01076F211F558B2A2512E1295`.

### From source

Building needs go 1.25.6+, cargo for the svg renderer, make and a C
compiler.

```sh
git clone --recurse-submodules https://github.com/nekorg/pawbar.git
cd pawbar
make
make init-config     # writes a starter config, skips if one exists
sudo make install    # /usr/local/bin; make PREFIX=~/.local install for a user install
```

Then add `pawbar` to your compositor's autostart. One instance covers every
monitor; a second one refuses to start.

To uninstall (leaves `~/.config/pawbar/` alone):

```sh
sudo make uninstall
```

## First config

pawbar reads `~/.config/pawbar/pawbar.yaml` (or under `$XDG_CONFIG_HOME`).
Every module ships defaults, so a bare name is a complete entry:

```yaml
right:
  - clock
```

That is a working bar. A more useful one, which is what
`make init-config` writes:

<<< @/examples/pawbar.yaml

Save the file and the bar reloads in place. To check a config without
touching the running bar:

```sh
pawbar config check
```

It prints every issue with its line, column and a "did you mean" where one
applies, and exits 1 if there were any.

## Where next

- [Compatibility](/docs/compatibility): what runs where, and which kitty
  you need.
- [Configuration](/docs/configuration): the whole schema, styling, states
  and mouse bindings.
- [Modules](/docs/modules): what each module offers.
- [Effects](/docs/effects): shaders, for when a plain bar is not enough.
- [CLI](/docs/cli): every command and flag.
- [FAQ](/docs/faq): when something looks wrong.

If it breaks, open an issue. If it purrs, tell a friend.
