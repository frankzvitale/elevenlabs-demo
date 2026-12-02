# ADR-0001: Go Backend, Official ElevenLabs Go SDK, and Pure-Go SQLite

## Status

Accepted

## Context

This service runs an always-on telephony control plane:
authenticated mid-call tool webhooks
(where tail latency is audible dead air to a patient),
HMAC-verified post-call webhook ingestion under HIPAA Zero Retention Mode,
a bounded-concurrency outbound dialer,
and a single-binary ops CLI for Slack triage and KPI reporting.

## Decision

Implement the backend and CLI in **Go** using the official
`github.com/elevenlabs/elevenlabs-go` SDK (`agents/twilio` and
`webhooks.ConstructEvent`) and pure-Go SQLite (`modernc.org/sqlite`).

## Rationale

- **Strong static checking and race detection**: Go's compiler, `golangci-lint`
  (`bodyclose`, `noctx`, `contextcheck`, `errorlint`, `gosec`, `durationcheck`),
  `govulncheck`, and `go test -race` catch unclosed HTTP bodies,
  missing request timeouts, and concurrency races statically or in the Gate.
- **Explicit failure paths and low p99 latency**:
  Mid-call tool webhooks must degrade cleanly under backend errors without
  blocking an async event loop or incurring interpreter/worker-tuning overhead.
- **Official SDK parity**:
  `github.com/elevenlabs/elevenlabs-go` supplies typed Twilio outbound calls
  and the same `ConstructEvent` HMAC-SHA256 webhook verifier shipped in
  ElevenLabs' Python and TypeScript SDKs.
- **Minimal HIPAA-friendly OCI surface**:
  Pure-Go SQLite avoids CGO library dependencies
  and packages into a small non-root `dockerTools.buildLayeredImage` OCI
  container.
- **Decoupled ad-hoc analysis**: Storing structured call records in SQLite
  (and exporting CSV/JSON via `rpm-voice report`)
  keeps ad-hoc SQL, DuckDB,
  or Python exploration independent of the backend service language.

## Trade-Offs & Revisit Triggers

- Go is more verbose than Python/FastAPI for rapid schema iteration.
  In a client engagement whose existing engineering team owns a Python codebase,
  matching the client's language often outweighs Go's static/runtime advantages.
- Move from SQLite to PostgreSQL
  when deploying multiple horizontal replicas of the webhook receiver behind a
  load balancer.
