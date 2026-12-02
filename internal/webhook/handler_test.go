package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/elevenlabs"
	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

func TestPostCallWebhookSignatureAndIngestion(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	signingKey := "unit-test-hmac-key"
	mux := http.NewServeMux()
	NewHandler(st, signingKey, nil).Register(mux)

	payload := map[string]any{
		"type": "post_call_transcription",
		"data": map[string]any{
			"conversation_id": "conv_amd_fp_01",
			"agent_id":        "agent_rpm_patient_checkin",
			"status":          "done",
			"metadata": map[string]any{
				"call_duration_secs": 31.5,
			},
			"conversation_initiation_client_data": map[string]any{
				"dynamic_variables": map[string]any{
					"patient_id": "pat_demo_001",
				},
			},
			"transcript": []any{
				map[string]any{"role": "agent", "message": "Hello, may I speak with Alex?", "turn_latency_ms": 510.0},
				map[string]any{"role": "user", "message": "Hello? Who is this?"},
				map[string]any{"role": "agent", "message": "This is Northstar Care Monitoring.", "turn_latency_ms": 840.0},
				map[string]any{"role": "user", "message": "Yes, hold on let me turn down the TV."},
				map[string]any{
					"role": "agent",
					"tool_calls": []any{
						map[string]any{"tool_name": "voicemail_detection"},
					},
					"tool_results": []any{
						map[string]any{"tool_name": "voicemail_detection", "result_value": "background_pause_detected", "is_error": false},
					},
				},
			},
			"analysis": map[string]any{
				"evaluation_criteria_results": map[string]any{
					"phi_verification_before_disclosure": map[string]any{"result": "success"},
					"voicemail_hipaa_compliance":         map[string]any{"result": "success"},
				},
				"data_collection_results": map[string]any{
					"identity_verified": map[string]any{"value": false},
					"voicemail_left":    map[string]any{"value": true},
					"call_outcome":      map[string]any{"value": "voicemail_left"},
				},
			},
		},
	}

	raw, _ := json.Marshal(payload)

	// Unsigned request must be rejected.
	badReq := httptest.NewRequestWithContext(ctx, http.MethodPost, PathPostCall, bytes.NewReader(raw))
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing signature, got %d", badRec.Code)
	}

	// Signed request must ingest and flag suspected AMD false positive.
	sig := elevenlabs.SignWebhookPayload(raw, signingKey, time.Now().UTC())
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, PathPostCall, bytes.NewReader(raw))
	req.Header.Set("ElevenLabs-Signature", sig)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	stored, err := st.GetCallRecord(ctx, "conv_amd_fp_01")
	if err != nil {
		t.Fatalf("GetCallRecord: %v", err)
	}
	if !stored.VoicemailDetected || !stored.SuspectedAMDFalsePositive {
		t.Fatalf("expected voicemail + suspected AMD false positive, got %+v", stored)
	}
	if stored.EvalPassedCount != 2 || stored.EvalTotalCount != 2 || stored.P95TurnLatencyMS != 840 {
		t.Fatalf("unexpected metrics: %+v", stored)
	}

	// Also verify call_initiation_failure ingestion.
	failPayload := map[string]any{
		"type": "call_initiation_failure",
		"data": map[string]any{
			"conversation_id": "conv_fail_01",
			"agent_id":        "agent_rpm_patient_checkin",
			"failure_reason":  "busy",
		},
	}
	failRaw, _ := json.Marshal(failPayload)
	failReq := httptest.NewRequestWithContext(ctx, http.MethodPost, PathPostCall, bytes.NewReader(failRaw))
	failReq.Header.Set("ElevenLabs-Signature", elevenlabs.SignWebhookPayload(failRaw, signingKey, time.Now().UTC()))
	failRec := httptest.NewRecorder()
	mux.ServeHTTP(failRec, failReq)
	if failRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for failure webhook, got %d", failRec.Code)
	}

	failed, err := st.GetCallRecord(ctx, "conv_fail_01")
	if err != nil {
		t.Fatalf("GetCallRecord failure: %v", err)
	}
	if failed.Status != "failed" || failed.FailureReason != "busy" {
		t.Fatalf("unexpected failure record: %+v", failed)
	}
}
