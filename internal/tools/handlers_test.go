package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

func setupToolMux(t *testing.T) (*http.ServeMux, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SeedDemoPatients(ctx); err != nil {
		t.Fatalf("SeedDemoPatients: %v", err)
	}
	mux := http.NewServeMux()
	NewHandler(st, "secret-token").Register(mux)
	return mux, st
}

func postToolJSON(t *testing.T, mux *http.ServeMux, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-RPM-Tool-Token", token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestToolAuthAndVerifyPatient(t *testing.T) {
	mux, _ := setupToolMux(t)

	unauth := postToolJSON(t, mux, PathVerifyPatient, "wrong", map[string]any{
		"patient_id":    "pat_demo_001",
		"date_of_birth": "1958-04-12",
	})
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauth.Code)
	}

	// Scheme-less Authorization header must be rejected; empty configured token must fail closed.
	rawAuthReq := httptest.NewRequestWithContext(context.Background(), http.MethodPost, PathVerifyPatient, bytes.NewReader([]byte(`{}`)))
	rawAuthReq.Header.Set("Authorization", "secret-token")
	rawAuthRec := httptest.NewRecorder()
	mux.ServeHTTP(rawAuthRec, rawAuthReq)
	if rawAuthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for scheme-less Authorization header, got %d", rawAuthRec.Code)
	}

	emptyAuthMux := http.NewServeMux()
	NewHandler(nil, "").Register(emptyAuthMux)
	emptyAuthRec := postToolJSON(t, emptyAuthMux, PathVerifyPatient, "", map[string]any{})
	if emptyAuthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when authToken is empty (fail-closed), got %d", emptyAuthRec.Code)
	}

	okRec := postToolJSON(t, mux, PathVerifyPatient, "secret-token", map[string]any{
		"patient_id":    "pat_demo_001",
		"date_of_birth": "1958-04-12",
	})
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", okRec.Code)
	}
	var resp map[string]any
	if err := json.NewDecoder(okRec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["verified"] != true || resp["patient_first_name"] != "Alex" {
		t.Fatalf("unexpected verify response: %+v", resp)
	}

	wrongDOB := postToolJSON(t, mux, PathVerifyPatient, "secret-token", map[string]any{
		"patient_id":    "pat_demo_001",
		"date_of_birth": "1999-01-01",
	})
	resp = nil
	_ = json.NewDecoder(wrongDOB.Body).Decode(&resp)
	if resp["verified"] != false {
		t.Fatalf("expected verified=false on mismatch, got %+v", resp)
	}
}

func TestRecordReadingThresholdsAndEscalation(t *testing.T) {
	mux, _ := setupToolMux(t)

	normalRec := postToolJSON(t, mux, PathRecordReading, "secret-token", map[string]any{
		"patient_id":  "pat_demo_001",
		"metric_type": "blood_pressure",
		"systolic":    126,
		"diastolic":   82,
		"heart_rate":  70,
	})
	if normalRec.Code != http.StatusOK {
		t.Fatalf("normal reading status: %d", normalRec.Code)
	}
	var resp map[string]any
	_ = json.NewDecoder(normalRec.Body).Decode(&resp)
	if resp["clinical_status"] != "normal" || resp["requires_escalation"] != false {
		t.Fatalf("unexpected normal reading response: %+v", resp)
	}

	critRec := postToolJSON(t, mux, PathRecordReading, "secret-token", map[string]any{
		"patient_id":  "pat_demo_002",
		"metric_type": "blood_pressure",
		"systolic":    186,
		"diastolic":   114,
	})
	resp = nil
	_ = json.NewDecoder(critRec.Body).Decode(&resp)
	if resp["clinical_status"] != "critical" || resp["requires_escalation"] != true {
		t.Fatalf("expected critical escalation, got %+v", resp)
	}

	escRec := postToolJSON(t, mux, PathEscalateSymptom, "secret-token", map[string]any{
		"patient_id":       "pat_demo_002",
		"severity":         "critical",
		"symptoms_summary": "Chest tightness and BP 186/114",
	})
	resp = nil
	_ = json.NewDecoder(escRec.Body).Decode(&resp)
	if resp["escalated"] != true || resp["transfer_recommended"] != true {
		t.Fatalf("unexpected escalation response: %+v", resp)
	}

	cbRec := postToolJSON(t, mux, PathScheduleCallback, "secret-token", map[string]any{
		"patient_id":       "pat_demo_001",
		"preferred_window": "tomorrow 14:00-16:00",
		"reason":           "away_from_device",
	})
	resp = nil
	_ = json.NewDecoder(cbRec.Body).Decode(&resp)
	if resp["scheduled"] != true {
		t.Fatalf("unexpected callback response: %+v", resp)
	}
}
