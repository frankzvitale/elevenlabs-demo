# Bland to ElevenLabs Migration Guide

Practical concept mapping and operational checklist
for migrating a high-volume healthcare outbound call center from Bland AI to the
ElevenLabs Agents Platform.

## Concept Mapping

| Bland AI concept | ElevenLabs Agents equivalent | Where it lives in this repo |
| --- | --- | --- |
| Conversational Pathway / Prompt | Agent prompt + Workflows / Subagents | `agents/agent_configs/rpm-patient-checkin.json` |
| `request_data` / Dynamic variables | `conversation_initiation_client_data.dynamic_variables` | `internal/dialer/dialer.go` |
| Custom Tools / Webhooks | Webhook Tools (`tool_configs/*.json` + `tool_ids`) | `agents/tool_configs/`, `internal/tools/` |
| Voicemail / AMD (`voicemail_action`, `voicemail_message`) | `built_in_tools.voicemail_detection` | `agents/agent_configs/rpm-patient-checkin.json` |
| Warm / Cold Transfer (`transfer_phone_number`) | `built_in_tools.transfer_to_number` | `agents/agent_configs/rpm-patient-checkin.json` |
| Post-call Webhook (`webhook`) | Workspace Post-Call Webhooks (`ElevenLabs-Signature` HMAC) | `internal/webhook/handler.go` |
| Analysis Schema / Pathway Tags | `platform_settings.data_collection` + `evaluation.criteria` | `agents/agent_configs/rpm-patient-checkin.json` |
| Batch Campaigns | Individual `/v1/convai/twilio/outbound-call` (for HIPAA ZRM) or Batch Calling | `internal/dialer/dialer.go` |
| Pronunciation / Keyword Boost | `conversation_config.asr.keywords` + Pronunciation Dictionaries | `agents/agent_configs/rpm-patient-checkin.json` |
| Manual QA test calls | Native Tests (`simulation`, `llm`, `tool`) with tool mocking | `agents/test_configs/` |

## Critical Migration Gotchas (Healthcare RPM)

1. **Zero Retention Mode (ZRM) requires your own audit store**:
   Under HIPAA + ZRM, ElevenLabs purges transcripts and audio immediately
   after a call completes.
   Verify your `/webhooks/elevenlabs/post-call` receiver is live, HMAC-verified,
   idempotent, and backed by durable storage *before* enabling ZRM in
   production.
2. **Do not use Batch Calling under ZRM**:
   Batch Calling does not support Zero Retention Mode.
   Use a paced per-call Twilio outbound dispatcher (`internal/dialer`) with
   local concurrency caps, DNC checks, and timezone calling windows.
3. **Never leak PHI on voicemail**: Carrier voicemail greetings vary wildly.
   Configure `voicemail_detection` with a neutral callback message
   (clinic name + callback phone only)
   and verify it with both `rpm-voice validate-agents`
   and `sim_voicemail_no_phi`.
4. **Expect latency and turn-taking differences**:
   Older RPM patients often pause while putting on a blood pressure cuff
   or reading a glucometer display.
   Tune `turn.turn_timeout` (8s)
   and `turn.silence_end_call_timeout` (20s) carefully
   and monitor `suspected_amd_false_positive` after rollout.
5. **Deploy backend tools before pushing agent configs**: In CI/CD
   (`.github/workflows/deploy.yml`), always deploy new/changed
   `/webhooks/tools/*` routes *before* running `elevenlabs agents push`, and
   validate route parity offline in `checks.agents-contract`.
