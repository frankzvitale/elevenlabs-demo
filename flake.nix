{
  description = "ElevenLabs healthcare RPM outbound voice AI demo";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs =
    {
      self,
      nixpkgs,
    }:
    let
      inherit (nixpkgs) lib;
      systems = [ "x86_64-linux" ];
      forAllSystems = lib.genAttrs systems;
    in
    {
      packages = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          elevenlabsCli = pkgs.callPackage ./pkgs/elevenlabs-cli/package.nix { };
          rpmVoice = pkgs.callPackage ./pkgs/rpm-voice { };
          container = pkgs.dockerTools.buildLayeredImage {
            name = "ghcr.io/frankzvitale/elevenlabs-rpm-voice";
            tag = rpmVoice.version;
            contents = [
              rpmVoice
              pkgs.cacert
              pkgs.tzdata
            ];
            fakeRootCommands = ''
              mkdir -p ./data ./tmp
              chown 65532:65532 ./data
              chmod 0750 ./data
              chmod 1777 ./tmp
            '';
            enableFakechroot = true;
            config = {
              User = "65532:65532";
              Entrypoint = [ (lib.getExe rpmVoice) ];
              Cmd = [
                "serve"
                "--addr"
                "0.0.0.0:8080"
                "--db"
                "/data/rpm-voice.db"
              ];
              Env = [
                "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
                "ZONEINFO=${pkgs.tzdata}/share/zoneinfo"
              ];
              ExposedPorts = {
                "8080/tcp" = { };
              };
              WorkingDir = "/data";
              Labels = {
                "org.opencontainers.image.title" = "elevenlabs-rpm-voice";
                "org.opencontainers.image.description" =
                  "Healthcare RPM outbound voice AI webhook server and dialer for ElevenLabs";
                "org.opencontainers.image.source" = "https://github.com/frankzvitale/elevenlabs-demo";
              };
            };
          };
        in
        {
          default = rpmVoice;
          rpm-voice = rpmVoice;
          elevenlabs-cli = elevenlabsCli;
          inherit container;
        }
      );

      checks = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          rpmVoice = self.packages.${system}.rpm-voice;
          elevenlabsCli = self.packages.${system}.elevenlabs-cli;
        in
        {
          rpm-voice = rpmVoice;
          elevenlabs-cli = elevenlabsCli;
          container = self.packages.${system}.container;
          agents-contract = pkgs.runCommand "agents-contract" { } ''
            mkdir -p "$out"
            ${lib.getExe rpmVoice} validate-agents --dir ${./agents} > "$out/validation.txt"
            cp -r ${./agents} ./agents-work
            chmod -R u+w ./agents-work
            (
              cd ./agents-work
              ${lib.getExe elevenlabsCli} agents status > "$out/status.txt"
              ${lib.getExe elevenlabsCli} agents graph --format mermaid > "$out/agent-graph.mmd"
              ${lib.getExe elevenlabsCli} tools diagram verify_patient_identity > "$out/tool-diagram.txt"
            )
          '';
        }
      );

      # Single aggregate installable for `nix-checks` and CI Gate runs.
      lib.gate = forAllSystems (
        system:
        let
          checks = lib.mapAttrs (
            name: check:
            if lib.isDerivation check then check else throw "checks.${system}.${name} is not a derivation."
          ) self.checks.${system};
        in
        nixpkgs.legacyPackages.${system}.linkFarm "gate" checks
      );
    };
}
