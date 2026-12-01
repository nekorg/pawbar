{
  description = "A kitten-panel based desktop panel for your desktop";

  inputs = {
    self.submodules = true;
    nixpkgs.url = "github:nixos/nixpkgs?ref=nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    {
      nixpkgs,
      flake-utils,
      ...
    }:
    flake-utils.lib.eachDefaultSystem (
      system:
      let
        pkgs = import nixpkgs {
          inherit system;
        };
      in
      {
        packages.default = pkgs.buildGoModule (finalAttrs: {
          pname = "pawbar";
          version = "0-unstable-2025-08-31";
          src = ./.;
          subPackages = [ "." ];
          # pawbar only ever runs inside a kitty it spawned itself, so the
          # terminal compatibility layer in vaxis is dead weight
          tags = [ "kittyonly" ];
          vendorHash = "sha256-eTgDxzV1ZZ0zdE+S5U4WWXgFLzFhT6KX57d0txq8iTU=";
          buildInputs = with pkgs; [
            udev
            librsvg
            cairo
          ];
          nativeBuildInputs = with pkgs; [ pkg-config ];
        });
      }
    );
}
