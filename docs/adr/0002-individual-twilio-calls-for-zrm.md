# ADR-0002: Individual Twilio Outbound Calls for HIPAA Zero Retention Mode

## Status

Accepted

## Context

Healthcare Remote Patient Monitoring (RPM) campaigns place hundreds of thousands
of outbound patient check-in calls per month while handling Protected Health
Information (PHI) under HIPAA.
ElevenLabs offers both a native Batch Calling API
and an individual Twilio outbound call endpoint
(`/v1/convai/twilio/outbound-call`).

## Decision

Dispatch outbound RPM check-in calls through a local paced worker pool
(`internal/dialer`) calling `/v1/convai/twilio/outbound-call` individually with
`call_recording_enabled: false`, bounded concurrency, token-bucket rate
limiting, DNC opt-out filtering, and patient-local TCPA calling windows
(`08:00`–`20:00`).

## Rationale

- **Zero Retention Mode compatibility**:
  ElevenLabs' native Batch Calling feature does not support Zero Retention Mode
  (ZRM).
  HIPAA deployments enforcing ZRM must initiate individual calls instead.
- **Regulatory and operational control**:
  Local per-patient dispatch enforces patient timezone calling windows,
  real-time DNC opt-outs, retry backoff,
  and workspace concurrency caps before any call hits Twilio.
- **Auditability**: Every dispatch and policy skip
  (`skipped_dnc`, `skipped_quiet_hours`, `failed`)
  is recorded locally alongside incoming HMAC-verified post-call webhooks.

## Trade-Offs & Revisit Triggers

- We own queue pacing and retry logic that Batch Calling would otherwise manage.
- Re-evaluate native Batch Calling only
  if ElevenLabs adds full ZRM + BAA support for batch campaigns
  and per-recipient timezone windows.
