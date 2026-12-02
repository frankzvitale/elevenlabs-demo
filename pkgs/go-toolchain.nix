{ system }:
let
  # Development owns these pins; package builds use the same committed sources.
  lock = builtins.fromJSON (builtins.readFile ../devenv.lock);
  rootInputs = lock.nodes.${lock.root}.inputs;
  nixpkgs = builtins.fetchTree lock.nodes.${rootInputs.nixpkgs}.locked;
  goOverlay = builtins.fetchTree lock.nodes.${rootInputs.go-overlay}.locked;
  pkgs = import nixpkgs.outPath {
    inherit system;
    overlays = [ (import goOverlay.outPath) ];
  };
in
rec {
  version = "1.27.4";
  package = pkgs.go-bin.versions.${version};
  buildGoModule = pkgs.lib.extendMkDerivation {
    constructDrv = pkgs.buildGoModule.override { go = package; };
    extendDrvArgs = _finalAttrs: args: {
      checkFlags = [ "-race" ] ++ args.checkFlags or [ ];
      # Test the whole module even when subPackages limits the build.
      checkPhase =
        args.checkPhase or ''
          runHook preCheck
          export GOFLAGS=''${GOFLAGS//-trimpath/}
          local flags=()
          concatTo flags checkFlags
          go test "''${flags[@]}" -p "$NIX_BUILD_CORES" ./...
          runHook postCheck
        '';
    };
  };
}
