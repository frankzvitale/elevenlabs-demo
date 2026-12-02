# ADR-0003: Prebuilt Static ElevenLabs CLI Packaging

## Status

Accepted

## Context

The repository needs the official Rust `elevenlabs` CLI
(`github.com/elevenlabs/cli`) in `devenv shell`, Nix `lib.gate`
(`checks.agents-contract`), and GitHub Actions deploy/test workflows.
Compiling the full Rust dependency tree from source takes several minutes
and strains modest WSL hosts and CI runners.

## Decision

Package upstream prebuilt static `musl` Linux
(and macOS)
release tarballs in `pkgs/elevenlabs-cli/package.nix` using `fetchurl`,
pinned SHA-256 hashes,
`meta.sourceProvenance = [ lib.sourceTypes.binaryNativeCode ]`, and
`versionCheckHook`.

## Rationale

- Realizes in ~2 seconds with zero Rust compilation on laptops, WSL, and CI.
- Fully pinned by version
  and SHA-256 hash—eliminating `curl | sh` drift between developer machines
  and CI.
- Static Linux `musl` builds require no `autoPatchelfHook`
  or dynamic OpenSSL wiring.

## Trade-Offs & Revisit Triggers

- Relies on upstream GitHub Release tarballs rather than building from source.
- Switch to `rustPlatform.buildRustPackage`
  if local source patches are ever required for a blocking upstream CLI bug.
