{
  description = "Status bar made of kitty windows";

  nixConfig = {
    extra-substituters = [ "https://nekorg.cachix.org" ];
    extra-trusted-public-keys = [ "nekorg.cachix.org-1:NwvZ37gVje3uvbdAXdK5w/G6Jx60wiX5iBLpdAyLo7g=" ];
  };

  inputs = {
    # the vaxis submodule: github: fetches leave submodules empty, so it comes
    # in as an input pinned to the same commit (ci checks they agree)
    pawxis = {
      url = "github:nekorg/pawxis/44001b85dc9f86d7fa48549675d957a8ec3a9584";
      flake = false;
    };
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    gomod2nix = {
      url = "github:nix-community/gomod2nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      gomod2nix,
      pawxis,
    }:
    let
      inherit (nixpkgs) lib;
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];
      version = lib.trim (builtins.readFile ./VERSION);
      rev = self.shortRev or self.dirtyShortRev or "unknown";
      overlay = final: _: {
        pawbar = final.callPackage ./nix/package.nix {
          src = self;
          inherit pawxis version rev;
        };
      };
      pkgsFor =
        system:
        import nixpkgs {
          inherit system;
          overlays = [
            gomod2nix.overlays.default
            overlay
          ];
        };
      eachSystem = f: lib.genAttrs systems (system: f (pkgsFor system));
    in
    {
      packages = eachSystem (pkgs: {
        pawbar = pkgs.pawbar;
        default = pkgs.pawbar;
      });

      overlays.default = lib.composeManyExtensions [
        gomod2nix.overlays.default
        overlay
      ];

      homeModules.default = import ./nix/hm-module.nix self;
      nixosModules.default = import ./nix/nixos-module.nix self;

      devShells = eachSystem (pkgs: {
        default = pkgs.mkShell {
          inputsFrom = [ pkgs.pawbar ];
          packages = [
            pkgs.gomod2nix
            pkgs.shader-slang
          ];
        };
      });
    };
}
