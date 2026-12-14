<div align="center">
  <img src="docs/public/pawbar.svg" alt="pawbar logo" width="160">
  <h1>pawbar</h1>
</div>

pawbar is a status bar where every goddamn surface is a kitty window. bar?
kitty. tray menu? kitty. calendar? kitty. tooltip? you already know.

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

* (build) go 1.27.4+, make, a C compiler, cargo. yes there's rust in here. no i won't
  apologize.
* (runtime) kitty 0.42.2+, 0.49+ for shaders
* (runtime) harfbuzz, freetype, fontconfig. if you don't have these, how are you
  reading this
* (optional) `slangc` for shaders, `i2c-dev` for DDC brightness, and whatever
  daemon your modules poke (upower, networkmanager, bluez, pipewire, ...)

### build

```sh
git clone --recurse-submodules https://github.com/nekorg/pawbar.git
cd pawbar
make && make init-config && sudo make install
```

then put `pawbar` in your autostart.

PRs and issues welcome.
