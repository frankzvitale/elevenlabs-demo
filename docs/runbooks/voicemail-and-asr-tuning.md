# Runbook: Voicemail Detection & ASR Tuning

How to safely tune voicemail detection, turn timeouts,
and clinical ASR transcription without introducing regressions
or HIPAA violations.

## 1. Diagnosing Voicemail Issues

Review recent voicemail metrics before changing any prompt or timing parameter:

```bash
rpm-voice report --format markdown
rpm-voice triage --anomalies
```

Watch two opposing failure modes:

- **False positives (hanging up on live humans)**:
  Check `suspected_amd_false_positive` in `rpm-voice report`.
  Common causes include noisy TV/radio background audio,
  elderly patients pausing while answering,
  or overly aggressive voicemail prompt instructions.
- **False negatives (talking to answering machines / credit burn)**:
  Check voicemail calls with `call_duration_secs > 30s`
  where `voicemail_detection` never fired.
  Common causes include short custom greetings
  ("Leave a message") or long carrier silence before the beep.

## 2. Tuning Parameters Safely

All changes live in `agents/agent_configs/rpm-patient-checkin.json`:

- **Voicemail system tool (`built_in_tools.voicemail_detection`)**:
  - Keep `voicemail_message` strictly clinical-neutral
    (`clinic_name` + `callback_phone` only).
    `rpm-voice validate-agents` blocks banned clinical terms in CI.
  - Refine the tool `description`
    and `# Voicemail Handling` prompt section to distinguish live interactive
    greetings ("Hello? Hold on a second") from automated carrier prompts.
- **Turn-taking (`conversation_config.turn`)**:
  - `turn_timeout` (default `8.0`s):
    give older patients enough time to check a cuff/glucometer screen
    before prompting again.
  - `silence_end_call_timeout`
    (default `20.0`s): cap dead-air credit burn on silent lines.
- **ASR keywords (`conversation_config.asr.keywords`)**:
  - Add frequently misheard medication names, device names, and clinical phrases
    (keep the list focused and deduplicated).

## 3. Regression Testing & Branch Rollout

Never push tuning edits directly to production without running the Gate
and ElevenLabs test suite on a branch:

```bash
# 1. Add a new regression fixture in agents/test_configs/ and link it in
#    agents/tests.json + attached_tests in rpm-patient-checkin.json.

# 2. Run the local offline Gate (checks HIPAA voicemail guardrails + graph)
devenv test

# 3. Push tools, tests, and agent branch, then execute the ElevenLabs test suite
cd agents
elevenlabs tools push
elevenlabs tests push
elevenlabs agents push --branch tune-voicemail-asr \
  --version-description "tune AMD description and add ASR keywords"
elevenlabs agents test rpm-patient-checkin
```

Once all attached tests pass on the staging branch
and the PR review is approved,
merge to `master` so `.github/workflows/deploy.yml` promotes the change
and re-runs the verification suite.
