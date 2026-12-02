package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStoreLifecycleAndIdempotentUpsert(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	if err := st.SeedDemoPatients(ctx); err != nil {
		t.Fatalf("SeedDemoPatients: %v", err)
	}

	pat, err := st.GetPatient(ctx, "pat_demo_001")
	if err != nil {
		t.Fatalf("GetPatient: %v", err)
	}
	if pat.FirstName != "Alex" || pat.DateOfBirth != "1958-04-12" {
		t.Fatalf("unexpected patient: %+v", pat)
	}

	if _, err := st.GetPatient(ctx, "pat_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	rec := CallRecord{
		ConversationID:   "conv_001",
		AgentID:          "agent_rpm_patient_checkin",
		PatientID:        "pat_demo_001",
		EventType:        "post_call_transcription",
		Status:           "done",
		CallDurationSecs: 82.5,
		AvgTurnLatencyMS: 620,
		P95TurnLatencyMS: 910,
		IdentityVerified: true,
		CallOutcome:      "reading_logged",
		ToolCallCount:    2,
		EvalPassedCount:  4,
		EvalTotalCount:   4,
		ReceivedAt:       time.Now().UTC(),
	}
	if err := st.UpsertCallRecord(ctx, rec); err != nil {
		t.Fatalf("UpsertCallRecord #1: %v", err)
	}
	// Duplicate webhook delivery must update cleanly without duplicate rows.
	rec.CallDurationSecs = 84.0
	if err := st.UpsertCallRecord(ctx, rec); err != nil {
		t.Fatalf("UpsertCallRecord #2: %v", err)
	}

	got, err := st.GetCallRecord(ctx, "conv_001")
	if err != nil {
		t.Fatalf("GetCallRecord: %v", err)
	}
	if got.CallDurationSecs != 84.0 || !got.IdentityVerified {
		t.Fatalf("unexpected call record after upsert: %+v", got)
	}

	summary, err := st.QueryReportSummary(ctx)
	if err != nil {
		t.Fatalf("QueryReportSummary: %v", err)
	}
	if summary.TotalCalls != 1 || summary.HumanAnsweredCalls != 1 || summary.OutcomeCounts["reading_logged"] != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}
