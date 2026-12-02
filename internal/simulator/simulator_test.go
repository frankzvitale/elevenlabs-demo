package simulator

import (
	"context"
	"testing"

	"github.com/frankzvitale/elevenlabs-demo/internal/config"
	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

func TestRunOfflineDemoEndToEnd(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg, err := config.LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}

	res, err := RunOfflineDemo(ctx, st, cfg)
	if err != nil {
		t.Fatalf("RunOfflineDemo: %v", err)
	}

	if res.ToolChecksRun != 5 || res.WebhooksPosted != 6 {
		t.Fatalf("unexpected simulation counts: %+v", res)
	}
	if res.DialerSummary.Dispatched != 2 || res.DialerSummary.SkippedDNC != 1 || res.DialerSummary.SkippedQuietHours != 1 {
		t.Fatalf("unexpected dialer summary: %+v", res.DialerSummary)
	}
	if res.ReportSummary.TotalCalls != 6 ||
		res.ReportSummary.InitiationFailures != 1 ||
		res.ReportSummary.VoicemailCalls != 2 ||
		res.ReportSummary.SuspectedAMDFalsePositive != 1 ||
		res.ReportSummary.EscalatedCalls != 1 {
		t.Fatalf("unexpected report summary: %+v", res.ReportSummary)
	}
}
