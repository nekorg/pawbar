self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.programs.pawbar;
in
{
  options.programs.pawbar = {
    enable = lib.mkEnableOption "pawbar, a status bar made of kitty windows";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      defaultText = lib.literalExpression "pawbar.packages.\${system}.default";
      description = "The pawbar package. kitty is not pulled in, it has to be on PATH.";
    };
  };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];
  };
}
