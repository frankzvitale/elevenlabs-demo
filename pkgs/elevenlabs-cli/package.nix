{
  lib,
  stdenvNoCC,
  fetchurl,
  versionCheckHook,
}:

let
  version = "1.16.0";
  sources = {
    x86_64-linux = {
      target = "x86_64-unknown-linux-musl";
      hash = "sha256-gLZrrBNv/Ofr72on+R7OCTFUlSWA80s+BbkcwYQkBDY=";
    };
    aarch64-linux = {
      target = "aarch64-unknown-linux-musl";
      hash = "sha256-47GgdccSvu3ZehcTIHuM2mia2JHojy7f+uUyYCGO+zI=";
    };
    x86_64-darwin = {
      target = "x86_64-apple-darwin";
      hash = "sha256-dBnjKZCb2WYIlHeQgaXxNOblIZC/s/b2uBcnUwkToQs=";
    };
    aarch64-darwin = {
      target = "aarch64-apple-darwin";
      hash = "sha256-wVclGxXQDmNBp533IYZ6poXtokNHhXgzusn6ibmY6I0=";
    };
  };
  platform =
    sources.${stdenvNoCC.hostPlatform.system}
      or (throw "Unsupported system for elevenlabs-cli: ${stdenvNoCC.hostPlatform.system}");
in

stdenvNoCC.mkDerivation (finalAttrs: {
  pname = "elevenlabs-cli";
  inherit version;

  src = fetchurl {
    url = "https://github.com/elevenlabs/cli/releases/download/v${finalAttrs.version}/elevenlabs-cli-${platform.target}.tar.gz";
    inherit (platform) hash;
  };

  sourceRoot = ".";

  installPhase = ''
    runHook preInstall
    bin=$(find . -maxdepth 2 -type f -name elevenlabs | head -n 1)
    if [[ -z "$bin" ]]; then
      echo "elevenlabs binary not found in archive" >&2
      exit 1
    fi
    install -Dm755 "$bin" "$out/bin/elevenlabs"
    runHook postInstall
  '';

  doInstallCheck = true;
  nativeInstallCheckInputs = [ versionCheckHook ];
  versionCheckProgramArg = "--version";

  meta = {
    description = "Command-line interface for the ElevenLabs API and Agents platform";
    homepage = "https://github.com/elevenlabs/cli";
    changelog = "https://github.com/elevenlabs/cli/releases/tag/v${finalAttrs.version}";
    license = lib.licenses.mit;
    sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
    platforms = builtins.attrNames sources;
    mainProgram = "elevenlabs";
  };
})
