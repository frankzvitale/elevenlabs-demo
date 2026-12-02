{
  lib,
  buildGoModule,
  tzdata,
  versionCheckHook,
}:

buildGoModule (finalAttrs: {
  pname = "rpm-voice";
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ../..;
    fileset = lib.fileset.unions [
      ../../go.mod
      ../../go.sum
      ../../cmd
      ../../internal
      ../../agents
    ];
  };

  vendorHash = "sha256-q0LRpdDKF3pIwxdfah3qC27cAvj6BsCZyxX/NUZCivo=";

  subPackages = [ "cmd/rpm-voice" ];

  ldflags = [
    "-s"
    "-w"
    "-X main.version=${finalAttrs.version}"
  ];

  nativeCheckInputs = [ tzdata ];

  preCheck = ''
    export ZONEINFO="${tzdata}/share/zoneinfo"
  '';

  doInstallCheck = true;
  nativeInstallCheckInputs = [ versionCheckHook ];
  versionCheckProgramArg = "--version";

  meta = {
    description = "Healthcare RPM outbound voice AI webhook service, dialer, and triage CLI for ElevenLabs";
    license = lib.licenses.mit;
    mainProgram = "rpm-voice";
  };
})
