# ElevenLabs Healthcare RPM Outbound Voice AI Demo

Production-oriented reference repository
for a healthcare Remote Patient Monitoring (RPM) outbound voice AI system built
on the ElevenLabs Agents Platform, Twilio outbound telephony, Go, and
Nix/`devenv`.

It models the day-to-day workflows of an ElevenLabs implementation
and support engineer migrating an outbound patient outreach center from Bland to
ElevenLabs: Agents-as-Code configuration management, HIPAA Zero Retention Mode
(ZRM) post-call webhook ingestion, mid-call server tools, paced outbound
dialing, voicemail/ASR tuning, evaluation test suites, and fast Slack incident
triage.

## Architecture

```mermaid
flowchart LR
  Dialer["rpm-voice dialer (TCPA/DNC paced)"] -->|"POST /v1/convai/twilio/outbound-call"| EL["ElevenLabs Agents + Twilio"]
  EL -->|"Mid-call tool webhooks (X-RPM-Tool-Token)"| Tools["rpm-voice /webhooks/tools/*"]
  EL -->|"Post-call webhooks (HMAC ElevenLabs-Signature)"| PostCall["rpm-voice /webhooks/elevenlabs/post-call"]
  Tools --> DB[("SQLite (ZRM audit store)")]
  PostCall --> DB
  DB --> Ops["rpm-voice triage & report"]
```

## Quickstart (100% Offline)

No ElevenLabs API key or Twilio account is required to run the full local demo
and verification suite:

```bash
# Enter the pinned development shell (Go 1.27, elevenlabs CLI 1.16, linters)
devenv shell

# Run the offline end-to-end demo (dialer + 4 tool webhooks + 6 signed webhooks)
go run ./cmd/rpm-voice simulate

# Inspect anomalies for Slack triage (catches AMD false positives & failures)
go run ./cmd/rpm-voice triage --anomalies
go run ./cmd/rpm-voice triage conv_demo_amd_false_positive

# Generate Slack-ready Markdown, JSON, or CSV operational reports
go run ./cmd/rpm-voice report --format markdown
go run ./cmd/rpm-voice report --format csv

# Validate Agents-as-Code HIPAA guardrails and backend route parity offline
go run ./cmd/rpm-voice validate-agents --dir ./agents

# Inspect ElevenLabs agent/tool/test dependency graph locally
(cd agents && elevenlabs agents graph)
(cd agents && elevenlabs tools diagram verify_patient_identity)
```

To run the live webhook server locally:

```bash
devenv up
```

## Verification Gate & Nix Outputs

`devenv test` is the repository [Gate](GLOSSARY.md#gate).
It runs the same pinned formatters, linters
(`golangci-lint`, `gitleaks`, `actionlint`, `zizmor`, `rumdl`, `deadnix`,
`statix`, `shellcheck`, `yamllint`), Go `-race` tests,
offline agent contract check, and OCI image build locally and in CI:

```bash
# Full Gate (source checks + Nix lib.gate)
devenv test

# Build individual Nix outputs
nix build --no-link path:.#rpm-voice
nix build --no-link path:.#elevenlabs-cli
nix build --no-link path:.#container
nix build --no-link path:.#lib.gate.x86_64-linux
```

## Connecting Live ElevenLabs & Twilio Credentials

1. Copy `.env.example` to `.env` and populate `ELEVENLABS_API_KEY`,
   `ELEVENLABS_AGENT_ID`, `ELEVENLABS_PHONE_NUMBER_ID`,
   `ELEVENLABS_WEBHOOK_SECRET`, and `TOOL_WEBHOOK_AUTH_TOKEN`.
2. Expose `rpm-voice serve` over HTTPS
   (for example via Cloudflare Tunnel or Tailscale Funnel)
   and register `/webhooks/elevenlabs/post-call`
   as your workspace post-call webhook.
3. Sync agents to a non-production branch first and run the attached test suite:

```bash
cd agents
elevenlabs tools push
elevenlabs tests push
elevenlabs agents push --branch staging --version-description "initial staging sync"
elevenlabs agents test rpm-patient-checkin
```

## Documentation

- [Glossary](GLOSSARY.md)
- [Coding Standards](CODING_STANDARDS.md)
- [Bland to ElevenLabs Migration Guide](docs/bland-to-elevenlabs.md)
- [Runbook: Incident Triage (2-Hour Slack SLA)](docs/runbooks/incident-triage.md)
- [Runbook: Voicemail Detection & ASR Tuning](docs/runbooks/voicemail-and-asr-tuning.md)
- Architecture Decision Records:
  - [ADR-0001: Go Backend, Official SDK, and Pure-Go SQLite](docs/adr/0001-go-backend-and-sqlite.md)
  - [ADR-0002: Individual Twilio Outbound Calls for HIPAA Zero Retention Mode](docs/adr/0002-individual-twilio-calls-for-zrm.md)
  - [ADR-0003: Prebuilt Static ElevenLabs CLI Packaging](docs/adr/0003-prebuilt-elevenlabs-cli-packaging.md)
