package elevenlabs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSDKClientPlaceTwilioOutboundCall(t *testing.T) {
	var received map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/convai/twilio/outbound-call" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("xi-api-key") != "test-api-key" {
			t.Errorf("unexpected api key header: %q", r.Header.Get("xi-api-key"))
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":         true,
			"message":         "call initiated",
			"conversation_id": "conv_mock_123",
			"callSid":         "CA00000000000000000000000000000123",
		})
	}))
	t.Cleanup(srv.Close)

	client := NewSDKClient("test-api-key", srv.URL, srv.Client())
	res, err := client.PlaceTwilioOutboundCall(context.Background(), OutboundCallRequest{
		AgentID:       "agent_rpm_patient_checkin",
		PhoneNumberID: "phnum_demo",
		ToNumber:      "+12025550101",
		UserID:        "pat_demo_001",
		DynamicVariables: map[string]any{
			"patient_id":         "pat_demo_001",
			"patient_first_name": "Alex",
		},
	})
	if err != nil {
		t.Fatalf("PlaceTwilioOutboundCall: %v", err)
	}
	if !res.Success || res.ConversationID != "conv_mock_123" || res.CallSID == "" {
		t.Fatalf("unexpected response: %+v", res)
	}
	if received["agent_id"] != "agent_rpm_patient_checkin" || received["call_recording_enabled"] != false {
		t.Fatalf("unexpected outbound request body: %+v", received)
	}
}

func TestVerifyAndSignWebhookEvent(t *testing.T) {
	body := []byte(`{"type":"post_call_transcription","data":{"conversation_id":"conv_sig_1"}}`)
	signingKey := "unit-test-hmac-key"
	sig := SignWebhookPayload(body, signingKey, time.Now().UTC())

	ev, err := VerifyWebhookEvent(body, sig, signingKey)
	if err != nil {
		t.Fatalf("VerifyWebhookEvent valid: %v", err)
	}
	if ev["type"] != "post_call_transcription" {
		t.Fatalf("unexpected event: %+v", ev)
	}

	if _, err := VerifyWebhookEvent(body, sig, "wrong-key"); err == nil {
		t.Fatal("expected signature failure for wrong secret")
	}

	staleSig := SignWebhookPayload(body, signingKey, time.Now().UTC().Add(-2*time.Hour))
	if _, err := VerifyWebhookEvent(body, staleSig, signingKey); err == nil {
		t.Fatal("expected timestamp tolerance failure for stale signature")
	}
}
