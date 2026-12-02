# Coding Standards

Judgement-call rules for code review.
Mechanical formatting, linting, secret scanning,
and static checks live in `devenv.nix`.

## Healthcare & Privacy Boundaries

- Never put real PHI, patient names, SSNs,
  or non-555 phone numbers in agent configs, prompts,
  dynamic variable placeholders, tests, or logs.
- Keep `platform_settings.privacy.zero_retention_mode` enabled
  and `call_recording_enabled` disabled by default on all outbound RPM agents.
- Keep `voicemail_message` strictly clinical-neutral
  (clinic name and callback number only; zero mention of conditions, readings,
  or devices).

## Telephony & Webhook Reliability

- Verify `ElevenLabs-Signature` on raw request bytes via
  `elevenlabs.VerifyWebhookEvent` before parsing or persisting any post-call
  payload.
- Keep post-call ingestion idempotent on `conversation_id`;
  ElevenLabs retries webhooks on transient failures.
- Mid-call tool webhooks should return structured fallback JSON on recoverable
  backend errors instead of crashing with raw `500` responses so the live voice
  agent can recover gracefully for the patient.
- Every webhook tool URL path in `agents/tool_configs/*.json` must match a route
  exported by `tools.RegisteredToolPaths()`.

## Go & Nix Conventions

- Propagate `context.Context` across all HTTP handlers, SQLite calls,
  and outbound API calls; never leave HTTP response bodies unclosed.
- Document any `gosec` suppression inline as `// #nosec Gxxx -- justification`.
- Keep `flake.nix` vanilla
  (no `flake-parts` or auto-discovery)
  and wire every cheap hermetic check into `checks.<system>`
  so it joins `lib.gate` automatically.
- Keep `devenv` `processes` guarded behind
  `lib.optionalAttrs (!config.devenv.isTesting)` so `devenv test` never starts
  background daemons.
