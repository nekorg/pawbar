<div align="center">
  <img src="docs/public/pawbar.svg" alt="pawbar logo" width="160">
  <h1>pawbar</h1>
</div>

pawbar is a status bar where every single surface is a kitty window. bar?
kitty. tray menu? kitty. calendar? kitty. tooltip? ...

turns out a terminal is a perfectly good GUI toolkit once you stop asking it to
pretend it's a VT100.

![screenshot](docs/public/screenshot.png)

<details>
<summary>yes, it can do all this shit. no, you shouldn't.</summary>

![pawbar cycling through a few configs](docs/public/capabilities.webp)

</details>

this is a whole config. every module ships sane defaults, so you only write
what you want different:

```yaml
left:
  - ws
  - window
middle:
  - clock:
      format: "{time:%a %H:%M}"
      states:
        hover: { format: "{time:%a %H:%M:%S}" }
right:
  - volume:
      effects: ripple
  - battery
```

save it and the bar reloads. the rest is in the
[docs](https://pawbar.codelif.in/docs/getting-started).

## install

### requirements

* (runtime) kitty 0.42.2+, 0.49+ for shaders
* (runtime) harfbuzz, freetype, fontconfig. if you don't have these, how are you
  reading this
* (optional) `slangc` for shaders, `i2c-dev` for DDC brightness, and whatever
  daemon your modules poke (upower, networkmanager, bluez, pipewire, ...)

### arch

on the AUR: `pawbar` builds from source, `pawbar-bin` is the prebuilt tarball.

### nix

`nix run github:nekorg/pawbar`, and there is a home-manager module. see
[the nix docs](https://pawbar.codelif.in/docs/install#nix).

### debian, ubuntu

the latest release is also an apt repo:

```sh
sudo curl -L https://codelif.in/codelif.asc -o /etc/apt/keyrings/pawbar.asc
echo "deb [signed-by=/etc/apt/keyrings/pawbar.asc] https://github.com/nekorg/pawbar/releases/latest/download ./" | sudo tee /etc/apt/sources.list.d/pawbar.list
sudo apt update
sudo apt install pawbar
```

### fedora

on COPR, for fedora 43 and newer:

```sh
sudo dnf copr enable @nekorg/pawbar
sudo dnf install pawbar
```

the `.deb` and signed `.rpm` files are also on the
[releases page](https://github.com/nekorg/pawbar/releases/latest).

### prebuilt

linux (x86_64 and aarch64, glibc 2.35+) and freebsd (x86_64) binaries live on
the [releases page](https://github.com/nekorg/pawbar/releases/latest), next to
checksums, a signature and build attestations. grab the tarball for your
arch and put `pawbar` on your PATH.

### build

needs go 1.25.6+, make (gmake on freebsd), a C compiler, cargo. yes there's
rust in here. no i won't apologize.

```sh
git clone https://github.com/nekorg/pawbar.git
cd pawbar
make && sudo make install
```

then put `pawbar` in your autostart. the first start writes an example config to
`~/.config/pawbar/pawbar.yaml` if you don't have one.

PRs and issues welcome.
