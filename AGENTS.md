# AGENTS.md

## Hard boundaries

- **HIPAA & synthetic data only**: never put real PHI, patient PII, credentials,
  API keys, or non-555 phone numbers in configs, prompts, tests, Git, or logs.
- **Zero Retention Mode**:
  keep `zero_retention_mode: true`
  and clinical-neutral `voicemail_message` text on every agent under
  `agents/agent_configs/`.
- **Vanilla flake wiring**:
  keep `flake.nix` plain Nix without `flake-parts` or auto-discovery.

## Read before acting

| When touching or doing | Read |
| --- | --- |
| Code review or Go/Nix judgement calls | [CODING_STANDARDS.md](CODING_STANDARDS.md) |
| Domain terminology or architectural decisions | [GLOSSARY.md](GLOSSARY.md) and [docs/adr/](docs/adr/0001-go-backend-and-sqlite.md) |
| GitHub Issues or PR tracker operations | [docs/agents/issue-tracker.md](docs/agents/issue-tracker.md) |
| Assigning triage labels | [docs/agents/triage-labels.md](docs/agents/triage-labels.md) |
| Bland migration or incident/voicemail runbooks | [docs/bland-to-elevenlabs.md](docs/bland-to-elevenlabs.md) and [docs/runbooks/incident-triage.md](docs/runbooks/incident-triage.md) |

## Verifying changes

`devenv.nix` owns formatting, lint settings, and hooks;
`devenv test` is the [Gate](GLOSSARY.md#gate)
and runs the same pinned checks locally and in CI.

- **Go changes**: run `go-test`, `go-lint`, and `devenv test`.
  Update `vendorHash` in `pkgs/rpm-voice/package.nix` whenever `go.mod`/`go.sum`
  changes.
- **Agent config changes (`agents/`)**: run `agents:validate`, `agents:graph`,
  and `devenv test` (which builds `checks.agents-contract`).
- **CI / Nix changes**: run `devenv test`
  (covers `actionlint`, `zizmor`, `deadnix`, `statix`, and `lib.gate`).
- **SHA-256 Git worktrees**:
  use `nix build path:.#<attr>` directly or `nix-checks`
  (which exports tracked files cleanly for Nix's `libgit2`).

## Agent skills

### Issue tracker

Issues and specs are tracked in GitHub Issues
(`frankzvitale/elevenlabs-demo`, via `gh`).
See `docs/agents/issue-tracker.md`.

### Triage labels

Default five canonical labels
(`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`).
See `docs/agents/triage-labels.md`.

### Domain docs

Single-context layout (`GLOSSARY.md` and `docs/adr/` at the repo root).
See `docs/agents/domain.md`.
