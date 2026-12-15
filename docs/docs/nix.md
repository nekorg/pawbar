---
prev:
  text: 'Getting started'
  link: '/docs/getting-started'
next:
  text: 'Compatibility'
  link: '/docs/compatibility'
---
# Nix

The pawbar repo is a flake. It gives you the package, an overlay, a NixOS
module and a home-manager module, for x86_64-linux and aarch64-linux.

kitty is not part of the package. You almost certainly have one already,
and pulling in nixpkgs' copy would add 600 MiB to pawbar's closure for the
privilege of shadowing it. pawbar finds kitty on your `PATH`, same as on any
other distro; `pawbar version` tells you which one it found.

## Trying it

```sh
nix run github:nekorg/pawbar
```

or keep it around:

```sh
nix profile install github:nekorg/pawbar
```

## Binary cache

Every commit on main and every release is built in CI and pushed to
`nekorg.cachix.org`. Without the cache, Nix compiles pawbar itself: Go,
Rust and some C, a few minutes on a decent machine.

`nix run` asks once whether to trust the cache the flake suggests; say yes
if your user is trusted. For a system flake, `nixConfig` from inputs is
ignored, so add it yourself:

```nix
nix.settings = {
  extra-substituters = [ "https://nekorg.cachix.org" ];
  extra-trusted-public-keys = [ "nekorg.cachix.org-1:NwvZ37gVje3uvbdAXdK5w/G6Jx60wiX5iBLpdAyLo7g=" ];
};
```

## In your flake

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    pawbar.url = "github:nekorg/pawbar";
  };
}
```

Don't add `pawbar.inputs.nixpkgs.follows = "nixpkgs"`. pawbar needs Go
1.27.4, which stable nixpkgs doesn't have, and building against your
nixpkgs instead of the pinned one means no cache hits either.

### Package and overlay

`pawbar.packages.${system}.default` is the package. If you'd rather have
`pkgs.pawbar`, add the overlay:

```nix
nixpkgs.overlays = [ pawbar.overlays.default ];
```

### NixOS module

```nix
{
  imports = [ pawbar.nixosModules.default ];
  programs.pawbar.enable = true;
}
```

| option | default | |
|---|---|---|
| `programs.pawbar.enable` | `false` | puts pawbar in `environment.systemPackages` |
| `programs.pawbar.package` | the flake's | the pawbar to install |

That's all it does. Config and startup are per user, which is what the
home-manager module is for.

### home-manager module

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

| option | default | |
|---|---|---|
| `enable` | `false` | installs pawbar |
| `package` | the flake's | the pawbar to install and run |
| `settings` | `{ }` | written to `~/.config/pawbar/pawbar.yaml`, see [configuration](/docs/configuration) |
| `effects` | `{ }` | name to a `.slang` file or its source, written to `~/.config/pawbar/effects/<name>.slang` |
| `extraArgs` | `[ ]` | extra flags for the service's `pawbar run`, e.g. `[ "--log-level=debug" ]` |
| `systemd.enable` | `false` | a user service that starts pawbar with your session |
| `systemd.target` | `"graphical-session.target"` | the target that starts and stops it |

All of them live under `programs.pawbar`.

Leave `settings` empty and no file is written, so a hand-kept
`pawbar.yaml` keeps working. When it isn't empty, the file is a symlink
into the store; pawbar watches it, and a `home-manager switch` reloads the
bar without a restart.

Effects need `slangc` at runtime: add `pkgs.shader-slang` to
`home.packages`.

The service runs `pawbar run` and gets kitty from the systemd user
manager's `PATH`. On NixOS that already includes your profiles. Elsewhere,
if kitty lives in `~/.nix-profile/bin`, have your compositor run
`systemctl --user import-environment PATH` before the target starts, or
pawbar won't find it.

## Hacking on it

```sh
git clone --recurse-submodules https://github.com/nekorg/pawbar.git
cd pawbar
nix develop      # go, rust, a C compiler, slangc and gomod2nix
make
```

After changing Go dependencies, run `gomod2nix` and commit
`gomod2nix.toml` with them, or the Nix build fails. After moving the
`vaxis` submodule, put its commit in the `pawxis` url in `flake.nix` and
run `nix flake lock`; CI refuses the two disagreeing.

A flake build calls itself `v0.1.1-<commit>`: the last release, from the
`VERSION` file, and the commit it was built from.
