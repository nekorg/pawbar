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
  pawxis,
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

  # gomod2nix links the ./vaxis replace to src's copy, empty in a github: fetch
  preBuild = ''
    chmod u+w vendor/go.rockorager.dev
    rm -rf vaxis vendor/go.rockorager.dev/vaxis
    cp -r ${pawxis} vaxis
    chmod -R u+w vaxis
    ln -s $PWD/vaxis vendor/go.rockorager.dev/vaxis
  '';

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
    install -Dm644 LICENSE -t $out/share/licenses/pawbar
    install -Dm644 docs/examples/pawbar.yaml -t $out/share/doc/pawbar/examples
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
