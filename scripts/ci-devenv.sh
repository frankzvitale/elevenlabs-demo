#!/usr/bin/env bash
# Bootstrap the locked devenv CLI from devenv.lock and run the given command.
set -euo pipefail

if (($# == 0)); then
  echo "usage: $0 <command> [args...]" >&2
  exit 2
fi

devenv_nixpkgs=$(jq -er '
  .nodes[.nodes[.root].inputs.nixpkgs].locked |
  select(.type == "github") |
  "github:\(.owner)/\(.repo)/\(.rev)"
' devenv.lock)

devenv_path="${RUNNER_TEMP:-/tmp}/elevenlabs-demo-devenv-cli"
nix build --out-link "$devenv_path" "${devenv_nixpkgs}#devenv"
export PATH="${devenv_path}/bin:${PATH}"

exec "$@"
