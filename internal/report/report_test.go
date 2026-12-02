package report

import (
	"strings"
	"testing"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

func TestReportFormatters(t *testing.T) {
	summary := store.ReportSummary{
		TotalCalls:                5,
		CompletedCalls:            4,
		InitiationFailures:        1,
		VoicemailCalls:            2,
		SuspectedAMDFalsePositive: 1,
		HumanAnsweredCalls:        2,
		VerifiedCalls:             2,
		EscalatedCalls:            1,
		AvgDurationSecs:           55.0,
		AvgTurnLatencyMS:          610.0,
		MaxP95TurnLatencyMS:       940.0,
		TotalToolCalls:            6,
		TotalToolErrors:           0,
		EvalPassed:                15,
		EvalTotal:                 16,
		OutcomeCounts:             map[string]int{"reading_logged": 1, "escalated_to_nurse": 1, "voicemail_left": 2},
		FailureReasonCounts:       map[string]int{"busy": 1},
	}

	md := FormatMarkdown(summary)
	for _, want := range []string{
		"Total Calls:** 5",
		"Human Answer Rate:** 50.0%",
		"suspected AMD false positives: 1",
		"Evaluation Pass Rate:** 93.8%",
		"`busy`: 1",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}

	js, err := FormatJSON(summary)
	if err != nil || !strings.Contains(js, `"total_calls": 5`) {
		t.Fatalf("FormatJSON failed: %v\n%s", err, js)
	}

	csvOut, err := FormatCSV([]store.CallRecord{
		{
			ConversationID: "conv_csv_1",
			AgentID:        "agent_rpm_patient_checkin",
			EventType:      "post_call_transcription",
			Status:         "done",
			CallOutcome:    "reading_logged",
			ReceivedAt:     time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC),
		},
	})
	if err != nil {
		t.Fatalf("FormatCSV: %v", err)
	}
	if !strings.Contains(csvOut, "conversation_id,agent_id") || !strings.Contains(csvOut, "conv_csv_1") {
		t.Fatalf("unexpected CSV:\n%s", csvOut)
	}
}
