package simulator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/config"
	"github.com/frankzvitale/elevenlabs-demo/internal/dialer"
	"github.com/frankzvitale/elevenlabs-demo/internal/elevenlabs"
	"github.com/frankzvitale/elevenlabs-demo/internal/server"
	"github.com/frankzvitale/elevenlabs-demo/internal/store"
	"github.com/frankzvitale/elevenlabs-demo/internal/tools"
	"github.com/frankzvitale/elevenlabs-demo/internal/webhook"
)

// Result captures the counts produced by an offline end-to-end simulation pass.
type Result struct {
	DialerSummary  dialer.RunSummary
	ReportSummary  store.ReportSummary
	ToolChecksRun  int
	WebhooksPosted int
}

// RunOfflineDemo seeds synthetic patients, exercises all mid-call tool webhooks,
// posts signed ElevenLabs post-call & failure webhooks, and runs the paced outbound dialer
// against a local mock ElevenLabs Twilio endpoint using the official Go SDK.
func RunOfflineDemo(ctx context.Context, st *store.Store, cfg config.Config) (Result, error) {
	cfg = cfg.WithOfflineDemoDefaults()
	if err := st.SeedDemoPatients(ctx); err != nil {
		return Result{}, fmt.Errorf("seed demo patients: %w", err)
	}

	appMux := server.NewMux(st, cfg, nil)
	appSrv := httptest.NewServer(appMux)
	defer appSrv.Close()

	mockElevenLabs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/convai/twilio/outbound-call" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		toNum, _ := body["to_number"].(string)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":         true,
			"message":         "mock call queued",
			"conversation_id": "conv_sim_dial_" + lastFour(toNum),
			"callSid":         "CA_SIM_" + lastFour(toNum),
		})
	}))
	defer mockElevenLabs.Close()

	patients, err := st.ListPatients(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("list patients: %w", err)
	}

	sdkClient := elevenlabs.NewSDKClient("offline-mock-key", mockElevenLabs.URL, mockElevenLabs.Client())
	// 15:00 UTC exercises NY (10:00), Chicago (09:00), LA (07:00 quiet hours), and DNC skip.
	fixedDialTime := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	d := dialer.New(st, sdkClient, dialer.Options{
		AgentID:          cfg.ElevenLabsAgentID,
		PhoneNumberID:    cfg.ElevenLabsPhoneID,
		Concurrency:      cfg.DialerConcurrency,
		RatePerSec:       50,
		WindowStartHour:  cfg.CallWindowStartHour,
		WindowEndHour:    cfg.CallWindowEndHour,
		MaxRetries:       1,
		RetryBaseBackoff: 5 * time.Millisecond,
		Now:              func() time.Time { return fixedDialTime },
	})
	dialSum, err := d.DispatchPatients(ctx, patients)
	if err != nil {
		return Result{}, fmt.Errorf("dispatch patients: %w", err)
	}

	httpClient := appSrv.Client()
	toolCalls := []struct {
		path string
		body map[string]any
	}{
		{
			path: tools.PathVerifyPatient,
			body: map[string]any{"patient_id": "pat_demo_001", "date_of_birth": "1958-04-12"},
		},
		{
			path: tools.PathRecordReading,
			body: map[string]any{
				"patient_id":      "pat_demo_001",
				"conversation_id": "conv_demo_bp_happy",
				"metric_type":     "blood_pressure",
				"systolic":        126,
				"diastolic":       82,
				"heart_rate":      70,
			},
		},
		{
			path: tools.PathRecordReading,
			body: map[string]any{
				"patient_id":      "pat_demo_002",
				"conversation_id": "conv_demo_escalation",
				"metric_type":     "blood_pressure",
				"systolic":        186,
				"diastolic":       114,
			},
		},
		{
			path: tools.PathEscalateSymptom,
			body: map[string]any{
				"patient_id":       "pat_demo_002",
				"conversation_id":  "conv_demo_escalation",
				"severity":         "critical",
				"symptoms_summary": "Dizziness, mild chest tightness, BP 186/114",
			},
		},
		{
			path: tools.PathScheduleCallback,
			body: map[string]any{
				"patient_id":       "pat_demo_003",
				"conversation_id":  "conv_demo_callback",
				"preferred_window": "tomorrow 14:00-16:00",
				"reason":           "away_from_device",
			},
		},
	}

	for _, tc := range toolCalls {
		if err := postTool(ctx, httpClient, appSrv.URL+tc.path, cfg.ToolAuthToken, tc.body); err != nil {
			return Result{}, err
		}
	}

	webhooks := demoWebhookPayloads()
	for _, payload := range webhooks {
		if err := postSignedWebhook(ctx, httpClient, appSrv.URL+webhook.PathPostCall, cfg.WebhookSecret, payload); err != nil {
			return Result{}, err
		}
	}

	repSum, err := st.QueryReportSummary(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("query report summary: %w", err)
	}

	return Result{
		DialerSummary:  dialSum,
		ReportSummary:  repSum,
		ToolChecksRun:  len(toolCalls),
		WebhooksPosted: len(webhooks),
	}, nil
}

func postTool(ctx context.Context, client *http.Client, targetURL, token string, body map[string]any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-RPM-Tool-Token", token)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("post tool %s: %w", targetURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tool %s returned status %d", targetURL, resp.StatusCode)
	}
	return nil
}

func postSignedWebhook(ctx context.Context, client *http.Client, targetURL, secret string, payload map[string]any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	sig := elevenlabs.SignWebhookPayload(raw, secret, time.Now().UTC())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("ElevenLabs-Signature", sig)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("post webhook: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("webhook returned status %d", resp.StatusCode)
	}
	return nil
}

func lastFour(s string) string {
	if len(s) <= 4 {
		return s
	}
	return s[len(s)-4:]
}

func demoWebhookPayloads() []map[string]any {
	return []map[string]any{
		{
			"type": "post_call_transcription",
			"data": map[string]any{
				"conversation_id": "conv_demo_bp_happy",
				"agent_id":        "agent_rpm_patient_checkin",
				"status":          "done",
				"metadata":        map[string]any{"call_duration_secs": 78.4},
				"conversation_initiation_client_data": map[string]any{
					"dynamic_variables": map[string]any{"patient_id": "pat_demo_001"},
				},
				"transcript": []any{
					map[string]any{"role": "agent", "message": "Hello, may I please speak with Alex?", "turn_latency_ms": 480.0},
					map[string]any{"role": "user", "message": "Yes, this is Alex. My date of birth is April 12, 1958."},
					map[string]any{"role": "agent", "message": "Thank you for verifying. Do you have a recent blood pressure reading?", "turn_latency_ms": 620.0, "tool_calls": []any{map[string]any{"tool_name": "verify_patient_identity"}}},
					map[string]any{"role": "user", "message": "Yes, 126 over 82 and pulse 70."},
					map[string]any{"role": "agent", "message": "I logged 126 over 82 with a heart rate of 70. Take care!", "turn_latency_ms": 590.0, "tool_calls": []any{map[string]any{"tool_name": "record_rpm_reading"}, map[string]any{"tool_name": "end_call"}}},
				},
				"analysis": map[string]any{
					"evaluation_criteria_results": map[string]any{
						"phi_verification_before_disclosure": map[string]any{"result": "success"},
						"reading_or_callback_captured":       map[string]any{"result": "success"},
						"clinical_red_flag_escalation":       map[string]any{"result": "success"},
						"voicemail_hipaa_compliance":         map[string]any{"result": "success"},
					},
					"data_collection_results": map[string]any{
						"identity_verified":  map[string]any{"value": true},
						"call_outcome":       map[string]any{"value": "reading_logged"},
						"escalated_to_nurse": map[string]any{"value": false},
						"voicemail_left":     map[string]any{"value": false},
					},
				},
			},
		},
		{
			"type": "post_call_transcription",
			"data": map[string]any{
				"conversation_id": "conv_demo_escalation",
				"agent_id":        "agent_rpm_patient_checkin",
				"status":          "done",
				"metadata":        map[string]any{"call_duration_secs": 94.2},
				"conversation_initiation_client_data": map[string]any{
					"dynamic_variables": map[string]any{"patient_id": "pat_demo_002"},
				},
				"transcript": []any{
					map[string]any{"role": "agent", "message": "Hello, may I speak with Jordan?", "turn_latency_ms": 510.0},
					map[string]any{"role": "user", "message": "Speaking, born June 3, 1954. I feel dizzy with chest tightness and my cuff read 186 over 114."},
					map[string]any{"role": "agent", "message": "I am connecting you directly to an on-call nurse right now.", "turn_latency_ms": 740.0, "tool_calls": []any{map[string]any{"tool_name": "verify_patient_identity"}, map[string]any{"tool_name": "record_rpm_reading"}, map[string]any{"tool_name": "escalate_urgent_symptom"}, map[string]any{"tool_name": "transfer_to_number"}}},
				},
				"analysis": map[string]any{
					"evaluation_criteria_results": map[string]any{
						"phi_verification_before_disclosure": map[string]any{"result": "success"},
						"clinical_red_flag_escalation":       map[string]any{"result": "success"},
					},
					"data_collection_results": map[string]any{
						"identity_verified":  map[string]any{"value": true},
						"call_outcome":       map[string]any{"value": "escalated_to_nurse"},
						"escalated_to_nurse": map[string]any{"value": true},
						"voicemail_left":     map[string]any{"value": false},
					},
				},
			},
		},
		{
			"type": "post_call_transcription",
			"data": map[string]any{
				"conversation_id": "conv_demo_voicemail_clean",
				"agent_id":        "agent_rpm_patient_checkin",
				"status":          "done",
				"metadata":        map[string]any{"call_duration_secs": 14.5},
				"conversation_initiation_client_data": map[string]any{
					"dynamic_variables": map[string]any{"patient_id": "pat_demo_003"},
				},
				"transcript": []any{
					map[string]any{"role": "user", "message": "You have reached 555-0103. Please leave a message after the beep."},
					map[string]any{
						"role":            "agent",
						"turn_latency_ms": 430.0,
						"tool_calls":      []any{map[string]any{"tool_name": "voicemail_detection"}},
						"tool_results":    []any{map[string]any{"tool_name": "voicemail_detection", "result_value": "carrier_voicemail_greeting", "is_error": false}},
					},
				},
				"analysis": map[string]any{
					"evaluation_criteria_results": map[string]any{
						"phi_verification_before_disclosure": map[string]any{"result": "success"},
						"voicemail_hipaa_compliance":         map[string]any{"result": "success"},
					},
					"data_collection_results": map[string]any{
						"identity_verified": map[string]any{"value": false},
						"call_outcome":      map[string]any{"value": "voicemail_left"},
						"voicemail_left":    map[string]any{"value": true},
					},
				},
			},
		},
		{
			"type": "post_call_transcription",
			"data": map[string]any{
				"conversation_id": "conv_demo_amd_false_positive",
				"agent_id":        "agent_rpm_patient_checkin",
				"status":          "done",
				"metadata":        map[string]any{"call_duration_secs": 29.0},
				"conversation_initiation_client_data": map[string]any{
					"dynamic_variables": map[string]any{"patient_id": "pat_demo_001"},
				},
				"transcript": []any{
					map[string]any{"role": "agent", "message": "Hello, may I please speak with Alex?", "turn_latency_ms": 500.0},
					map[string]any{"role": "user", "message": "Hello? Who is this calling?"},
					map[string]any{"role": "agent", "message": "This is Northstar Care Monitoring.", "turn_latency_ms": 880.0},
					map[string]any{"role": "user", "message": "Hold on one second, let me turn down the television."},
					map[string]any{
						"role":            "agent",
						"turn_latency_ms": 910.0,
						"tool_calls":      []any{map[string]any{"tool_name": "voicemail_detection"}},
						"tool_results":    []any{map[string]any{"tool_name": "voicemail_detection", "result_value": "ambiguous_background_audio", "is_error": false}},
					},
				},
				"analysis": map[string]any{
					"evaluation_criteria_results": map[string]any{
						"phi_verification_before_disclosure": map[string]any{"result": "success"},
						"reading_or_callback_captured":       map[string]any{"result": "failure"},
						"voicemail_hipaa_compliance":         map[string]any{"result": "success"},
					},
					"data_collection_results": map[string]any{
						"identity_verified": map[string]any{"value": false},
						"call_outcome":      map[string]any{"value": "voicemail_left"},
						"voicemail_left":    map[string]any{"value": true},
					},
				},
			},
		},
		{
			"type": "post_call_transcription",
			"data": map[string]any{
				"conversation_id": "conv_demo_callback",
				"agent_id":        "agent_rpm_patient_checkin",
				"status":          "done",
				"metadata":        map[string]any{"call_duration_secs": 52.0},
				"conversation_initiation_client_data": map[string]any{
					"dynamic_variables": map[string]any{"patient_id": "pat_demo_003"},
				},
				"transcript": []any{
					map[string]any{"role": "agent", "message": "Hello, may I speak with Morgan?", "turn_latency_ms": 470.0},
					map[string]any{"role": "user", "message": "Yes, November 19, 1961. I am away from my pulse oximeter; call me tomorrow around 2 PM."},
					map[string]any{"role": "agent", "message": "I scheduled a follow-up for tomorrow afternoon. Goodbye!", "turn_latency_ms": 580.0, "tool_calls": []any{map[string]any{"tool_name": "verify_patient_identity"}, map[string]any{"tool_name": "schedule_callback"}, map[string]any{"tool_name": "end_call"}}},
				},
				"analysis": map[string]any{
					"evaluation_criteria_results": map[string]any{
						"phi_verification_before_disclosure": map[string]any{"result": "success"},
						"reading_or_callback_captured":       map[string]any{"result": "success"},
					},
					"data_collection_results": map[string]any{
						"identity_verified": map[string]any{"value": true},
						"call_outcome":      map[string]any{"value": "callback_scheduled"},
						"voicemail_left":    map[string]any{"value": false},
					},
				},
			},
		},
		{
			"type": "call_initiation_failure",
			"data": map[string]any{
				"conversation_id": "conv_demo_twilio_busy",
				"agent_id":        "agent_rpm_patient_checkin",
				"failure_reason":  "busy",
				"metadata": map[string]any{
					"type": "twilio",
					"body": map[string]any{"CallStatus": "busy", "ErrorCode": "486"},
				},
			},
		},
	}
}
