package triage

import (
	"strings"
	"testing"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

func TestFormatCallMarkdownAndAnomalyDetection(t *testing.T) {
	normal := store.CallRecord{
		ConversationID:   "conv_ok",
		AgentID:          "agent_rpm_patient_checkin",
		EventType:        "post_call_transcription",
		Status:           "done",
		CallDurationSecs: 60,
		EvalPassedCount:  4,
		EvalTotalCount:   4,
		ReceivedAt:       time.Now().UTC(),
	}
	if IsAnomaly(normal) {
		t.Fatal("expected normal call not to be flagged as anomaly")
	}

	flagged := store.CallRecord{
		ConversationID:            "conv_fp",
		AgentID:                   "agent_rpm_patient_checkin",
		PatientID:                 "pat_demo_001",
		EventType:                 "post_call_transcription",
		Status:                    "done",
		CallDurationSecs:          34.0,
		AvgTurnLatencyMS:          640,
		P95TurnLatencyMS:          920,
		VoicemailDetected:         true,
		VoicemailReason:           "pause_timeout",
		SuspectedAMDFalsePositive: true,
		CallOutcome:               "voicemail_left",
		ToolCallCount:             1,
		EvalPassedCount:           3,
		EvalTotalCount:            4,
		TranscriptJSON:            `[{"role":"user","message":"Hello?"},{"role":"agent","turn_latency_ms":920,"tool_calls":[{"tool_name":"voicemail_detection"}]}]`,
		AnalysisJSON:              `{"evaluation_criteria_results":{"voicemail_hipaa_compliance":{"result":"success"},"reading_or_callback_captured":{"result":"failure"}}}`,
		ReceivedAt:                time.Now().UTC(),
	}
	if !IsAnomaly(flagged) {
		t.Fatal("expected AMD false positive call to be flagged as anomaly")
	}

	md := FormatCallMarkdown(flagged)
	for _, want := range []string{
		"conv_fp",
		"SUSPECTED FALSE POSITIVE",
		"amd_false_positive_suspect",
		"voicemail_hipaa_compliance",
		"[tools: voicemail_detection]",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("expected markdown to contain %q, got:\n%s", want, md)
		}
	}

	list := FormatCallListMarkdown([]store.CallRecord{normal, flagged}, true)
	if strings.Contains(list, "conv_ok") || !strings.Contains(list, "conv_fp") {
		t.Fatalf("unexpected anomaly filter output:\n%s", list)
	}

	// Verify live ElevenLabs conversation_turn_metrics TTFB format renders per-turn latency.
	liveRec := store.CallRecord{
		ConversationID: "conv_live_metrics",
		AgentID:        "agent_rpm_patient_checkin",
		EventType:      "post_call_transcription",
		Status:         "done",
		TranscriptJSON: `[{"role":"agent","message":"Hello","conversation_turn_metrics":{"metrics":{"convai_llm_service_ttfb":{"elapsed_time":0.642}}}}]`,
		ReceivedAt:     time.Now().UTC(),
	}
	if !strings.Contains(FormatCallMarkdown(liveRec), "(642ms)") {
		t.Fatalf("expected live TTFB latency in transcript timeline:\n%s", FormatCallMarkdown(liveRec))
	}
}
