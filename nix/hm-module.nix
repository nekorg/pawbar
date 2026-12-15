self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.programs.pawbar;
  # 1.1 output starts with a %YAML directive, which older pawbars reject
  yaml = pkgs.formats.yaml_1_2 { };
  inherit (lib) mkOption types;
in
{
  options.programs.pawbar = {
    enable = lib.mkEnableOption "pawbar, a status bar made of kitty windows";

    package = mkOption {
      type = types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      defaultText = lib.literalExpression "pawbar.packages.\${system}.default";
      description = "The pawbar package. kitty is not pulled in, it has to be on PATH.";
    };

    settings = mkOption {
      inherit (yaml) type;
      default = { };
      example = lib.literalExpression ''
        {
          bar.left = [ "ws" ];
          bar.right = [ "clock" ];
        }
      '';
      description = ''
        Written to {file}`$XDG_CONFIG_HOME/pawbar/pawbar.yaml`. Left empty, no
        file is written and a hand-written one keeps working. See
        <https://pawbar.codelif.in/docs/> for the format.
      '';
    };

    effects = mkOption {
      type = types.attrsOf (types.either types.path types.lines);
      default = { };
      description = ''
        Shader effects by name, as a .slang file or its source. Each lands in
        {file}`$XDG_CONFIG_HOME/pawbar/effects/<name>.slang`, the default
        effects_dir.
      '';
    };

    extraArgs = mkOption {
      type = types.listOf types.str;
      default = [ ];
      example = [ "--log-level=debug" ];
      description = "Extra arguments for the service's `pawbar run`.";
    };

    systemd = {
      enable = lib.mkEnableOption "a systemd user service that starts pawbar";

      target = mkOption {
        type = types.str;
        default = "graphical-session.target";
        description = "The user target that starts and stops pawbar.";
      };
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];

    xdg.configFile =
      lib.optionalAttrs (cfg.settings != { }) {
        "pawbar/pawbar.yaml".source = yaml.generate "pawbar.yaml" cfg.settings;
      }
      // lib.mapAttrs' (
        name: effect:
        lib.nameValuePair "pawbar/effects/${name}.slang" (
          if builtins.isPath effect || lib.isStorePath effect then
            { source = effect; }
          else
            { text = effect; }
        )
      ) cfg.effects;

    systemd.user.services.pawbar = lib.mkIf cfg.systemd.enable {
      Unit = {
        Description = "pawbar status bar";
        Documentation = "https://pawbar.codelif.in/docs/";
        PartOf = [ cfg.systemd.target ];
        After = [ cfg.systemd.target ];
      };
      Service = {
        ExecStart = "${lib.getExe cfg.package} run ${lib.escapeShellArgs cfg.extraArgs}";
        Restart = "on-failure";
      };
      Install.WantedBy = [ cfg.systemd.target ];
    };
  };
}
