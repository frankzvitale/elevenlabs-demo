# Glossary

Canonical terms used across code, agent configs, issues, and runbooks.

## Agents as Code

Managing ElevenLabs agents, webhook tools,
and evaluation tests as versioned JSON files under `agents/`
(`agents.json`, `tools.json`, `tests.json`)
synced through the `elevenlabs` CLI rather than hand-edited in the web
dashboard.

## AMD False Positive

An Answering Machine Detection
(voicemail detection)
trigger that ends or drops a voicemail onto a live human caller.
In this repository, `suspected_amd_false_positive` flags calls
where `voicemail_detection` fired after interactive human speech
or late in the call.

## Calling Window

Patient-local TCPA-safe hours
(default `08:00`–`20:00` in the patient's IANA timezone)
during which the outbound dialer is permitted to place automated check-in calls.

## Clinical Red-Flag Escalation

A safety workflow triggered when a verified patient reports urgent symptoms
(such as chest pain, shortness of breath, or severe dizziness)
or a critical vital reading
(for example BP >= 180/120, SpO2 < 90%, or glucose < 70 mg/dL).
The agent logs the event via `escalate_urgent_symptom`
and initiates a live `transfer_to_number` without offering medical advice.

## Gate

The canonical verification pass
(`devenv test`),
which checks formatting, linters, security hooks, Go `-race` tests,
offline agent contract validation,
and Nix `lib.gate` builds identically locally and in CI.

## Inner Loop

Fast local commands used while iterating before running the Gate
(`go-test`, `go-lint`, `agents:validate`, `demo:simulate`).

## Mid-Call Server Tool

An authenticated HTTPS endpoint under `/webhooks/tools/*` invoked synchronously
by an ElevenLabs agent during an active conversation (such as
`verify_patient_identity` or `record_rpm_reading`).

## Post-Call Webhook

An asynchronous HMAC-SHA256-signed callback (`ElevenLabs-Signature`) delivered
to `/webhooks/elevenlabs/post-call` after a call ends
(`post_call_transcription`, `post_call_audio`, or `call_initiation_failure`).

## RPM Check-In

An automated outbound call prompting an enrolled Remote Patient Monitoring
patient with missed device readings to verify identity and report a vital sign
reading or schedule a follow-up callback.

## Zero Retention Mode (ZRM)

An ElevenLabs HIPAA privacy setting
(`zero_retention_mode: true`)
that purges transcripts, audio,
and conversation logs from ElevenLabs storage immediately after call completion,
making an idempotent post-call webhook store mandatory for auditability
and reporting.
