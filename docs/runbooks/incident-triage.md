# Runbook: Incident Triage (2-Hour Slack SLA)

Procedure for triaging client-reported voice AI issues in a shared Slack channel
with a 2-hour first-response target.

## Step 1: Acknowledge & Collect Identifiers (Within 15 Minutes)

Acknowledge the report in Slack and confirm you have at least one identifier:

- `conversation_id` (preferred) or Twilio `CallSid`
- Approximate timestamp (with timezone) and patient/campaign cohort
  (never paste PHI into Slack; reference synthetic or internal IDs only)
- Observed symptom: call never rang, hung up on a live human,
  misheard a reading, failed a tool call, or missed a clinical escalation

## Step 2: Pull the Call Breakdown

Run the triage CLI against the ingested post-call store
(or inspect live via `elevenlabs agents conversations get <id>` if ZRM is
disabled in staging):

```bash
# Inspect a specific call
rpm-voice triage <conversation_id>

# Or scan recent anomalies across the fleet
rpm-voice triage --anomalies --limit 50

# Pull a quick KPI snapshot to see if the issue is isolated or systemic
rpm-voice report --format markdown
```

## Step 3: Classify the Failure Bucket

| Bucket | Signals in `rpm-voice triage` | First-line action |
| --- | --- | --- |
| **Telephony / Carrier** | `event_type: call_initiation_failure`, `failure_reason: busy\|no-answer\|sip_*` | Check Twilio debugger/SIP error code, caller ID spam reputation, and rate limits. |
| **Voicemail / AMD False Positive** | `voicemail_detected: true` + `SUSPECTED FALSE POSITIVE`, human speech in transcript | Follow [Voicemail Detection & ASR Tuning](voicemail-and-asr-tuning.md); add the transcript as a regression test in `agents/test_configs/`. |
| **ASR / Transcription Mishearing** | Garbled drug/device names or numbers in transcript | Add terms to `conversation_config.asr.keywords` or pronunciation dictionary; re-run tests. |
| **Mid-Call Tool Error** | `tool_errors > 0` or high `p95_turn_latency_ms` | Inspect `rpm-voice` server logs for `/webhooks/tools/*` auth, timeout, or upstream EHR errors. |
| **Prompt / Compliance Drift** | `eval_failed` on `phi_verification_before_disclosure` or `clinical_red_flag_escalation` | Treat as high priority. Reproduce via `elevenlabs agents test`, fix prompt/branch, and escalate to the senior lead before prod promotion. |

## Step 4: Respond Clearly in Slack

Structure your update so client engineering and ops get immediate clarity:

1. **Scope**: Isolated call vs. % of today's cohort
   (include numbers from `rpm-voice report`).
2. **Root cause**: Concrete finding from transcript/tool/Twilio logs (no PHI).
3. **Action & ETA**: Config branch PR / test addition / escalation to senior
   lead or ElevenLabs support ticket with `conversation_id`.

## Escalation Criteria (Page / Loop In Senior Lead Immediately)

- Any confirmed PHI disclosure prior to identity verification or on voicemail
- Any missed clinical red-flag escalation or failed nurse transfer
- Sustained `call_initiation_failure` > 5%
  or webhook signature errors blocking ZRM ingestion
- Systemic latency spike (`p95_turn_latency_ms > 2000ms`) across multiple calls
