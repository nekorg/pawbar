{
  lib,
  buildGoApplication,
  go,
  rustPlatform,
  cargo,
  rustc,
  patchelf,
  freetype,
  fontconfig,
  harfbuzz,
  makeFontsConf,
  dejavu_fonts,
  src,
  version,
  rev,
}:

buildGoApplication {
  pname = "pawbar";
  version = lib.removePrefix "v" version;
  inherit src go;
  pwd = src;
  modules = src + "/gomod2nix.toml";

  cargoDeps = rustPlatform.importCargoLock { lockFile = "${src}/native/resvg/Cargo.lock"; };
  cargoRoot = "native/resvg";
  nativeBuildInputs = [
    rustPlatform.cargoSetupHook
    cargo
    rustc
    patchelf
  ];

  # the freestanding hold binary has no libc to back a stack protector
  hardeningDisable = [ "stackprotector" ];

  buildPhase = ''
    runHook preBuild
    make pawbar VERSION=${version}-${rev}
    runHook postBuild
  '';

  checkPhase = ''
    runHook preCheck
    export LD_LIBRARY_PATH=${
      lib.makeLibraryPath [
        freetype
        fontconfig
        harfbuzz
      ]
    }
    export FONTCONFIG_FILE=${makeFontsConf { fontDirectories = [ dejavu_fonts ]; }}
    make test
    runHook postCheck
  '';

  installPhase = ''
    runHook preInstall
    make install DESTDIR=$out PREFIX=
    install -Dm644 LICENSE packaging/THIRD-PARTY-LICENSES -t $out/share/licenses/pawbar
    mkdir -p $out/share/doc/pawbar
    cp -r docs/examples $out/share/doc/pawbar/
    runHook postInstall
  '';

  # after fixup's rpath shrinking, which would drop these: they're dlopened
  postFixup = ''
    patchelf --add-rpath ${
      lib.makeLibraryPath [
        freetype
        fontconfig
        harfbuzz
      ]
    } $out/bin/pawbar
  '';

  meta = {
    description = "Status bar made of kitty windows";
    homepage = "https://github.com/nekorg/pawbar";
    license = lib.licenses.bsd3;
    platforms = lib.platforms.linux;
    mainProgram = "pawbar";
  };
}
