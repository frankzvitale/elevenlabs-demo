{
  pkgs,
  callPackage ? pkgs.callPackage,
}:

let
  goToolchain = import ../go-toolchain.nix {
    system = pkgs.stdenv.hostPlatform.system;
  };
in
callPackage ./package.nix {
  inherit (goToolchain) buildGoModule;
}
