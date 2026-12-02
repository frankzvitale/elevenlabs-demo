package tools

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/store"
	"github.com/google/uuid"
)

const (
	PathVerifyPatient    = "/webhooks/tools/verify-patient"
	PathRecordReading    = "/webhooks/tools/record-reading"
	PathScheduleCallback = "/webhooks/tools/schedule-callback"
	PathEscalateSymptom  = "/webhooks/tools/escalate-symptom"

	maxToolBodyBytes = 64 << 10
)

// RegisteredToolPaths returns every mid-call tool webhook HTTP path exposed by the server.
// The offline agent contract validator checks that agents/tool_configs/*.json target only these routes.
func RegisteredToolPaths() []string {
	return []string{
		PathVerifyPatient,
		PathRecordReading,
		PathScheduleCallback,
		PathEscalateSymptom,
	}
}

// Handler serves authenticated mid-call webhook tools invoked by ElevenLabs agents.
type Handler struct {
	store     *store.Store
	authToken string
	now       func() time.Time
}

// NewHandler constructs a tool webhook handler backed by st.
func NewHandler(st *store.Store, authToken string) *Handler {
	return &Handler{
		store:     st,
		authToken: authToken,
		now:       func() time.Time { return time.Now().UTC() },
	}
}

// Register mounts all mid-call tool routes onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST "+PathVerifyPatient, h.withAuth(h.handleVerifyPatient))
	mux.HandleFunc("POST "+PathRecordReading, h.withAuth(h.handleRecordReading))
	mux.HandleFunc("POST "+PathScheduleCallback, h.withAuth(h.handleScheduleCallback))
	mux.HandleFunc("POST "+PathEscalateSymptom, h.withAuth(h.handleEscalateSymptom))
}

func (h *Handler) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.authToken == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "tool authentication token is not configured",
			})
			return
		}
		got := r.Header.Get("X-RPM-Tool-Token")
		if got == "" {
			if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
				got = bearer
			}
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(h.authToken)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "unauthorized tool request",
			})
			return
		}
		next(w, r)
	}
}

type verifyPatientRequest struct {
	PatientID   string `json:"patient_id"`
	DateOfBirth string `json:"date_of_birth"`
}

func (h *Handler) handleVerifyPatient(w http.ResponseWriter, r *http.Request) {
	var req verifyPatientRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.PatientID == "" || req.DateOfBirth == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"verified": false,
			"error":    "patient_id and date_of_birth are required",
		})
		return
	}

	pat, err := h.store.GetPatient(r.Context(), req.PatientID)
	if errors.Is(err, store.ErrNotFound) {
		// Do not reveal whether the patient_id exists to an unverified caller.
		writeJSON(w, http.StatusOK, map[string]any{
			"verified": false,
			"message":  "Date of birth did not match our records.",
		})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"verified":       false,
			"temporaryError": true,
			"message":        "Verification service temporarily unavailable; offer nurse callback.",
		})
		return
	}

	matched := subtle.ConstantTimeCompare(
		[]byte(strings.TrimSpace(req.DateOfBirth)),
		[]byte(strings.TrimSpace(pat.DateOfBirth)),
	) == 1

	if !matched {
		writeJSON(w, http.StatusOK, map[string]any{
			"verified": false,
			"message":  "Date of birth did not match our records.",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"verified":           true,
		"patient_first_name": pat.FirstName,
	})
}

type recordReadingRequest struct {
	PatientID      string `json:"patient_id"`
	ConversationID string `json:"conversation_id,omitempty"`
	MetricType     string `json:"metric_type"`
	Systolic       *int   `json:"systolic,omitempty"`
	Diastolic      *int   `json:"diastolic,omitempty"`
	HeartRate      *int   `json:"heart_rate,omitempty"`
	SpO2Percent    *int   `json:"spo2_percent,omitempty"`
	GlucoseMgDL    *int   `json:"glucose_mg_dl,omitempty"`
	Notes          string `json:"notes,omitempty"`
}

func (h *Handler) handleRecordReading(w http.ResponseWriter, r *http.Request) {
	var req recordReadingRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.PatientID == "" || req.MetricType == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"recorded": false,
			"error":    "patient_id and metric_type are required",
		})
		return
	}

	clinicalStatus, requiresEscalation, validationErr := classifyReading(req)
	if validationErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"recorded": false,
			"error":    validationErr.Error(),
		})
		return
	}

	readingID := "rdg_" + uuid.NewString()[:8]
	reading := store.RPMReading{
		ID:                 readingID,
		PatientID:          req.PatientID,
		ConversationID:     req.ConversationID,
		MetricType:         req.MetricType,
		Systolic:           req.Systolic,
		Diastolic:          req.Diastolic,
		HeartRate:          req.HeartRate,
		SpO2Percent:        req.SpO2Percent,
		GlucoseMgDL:        req.GlucoseMgDL,
		ClinicalStatus:     clinicalStatus,
		RequiresEscalation: requiresEscalation,
		Notes:              req.Notes,
		RecordedAt:         h.now(),
	}
	if err := h.store.InsertReading(r.Context(), reading); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"recorded":       false,
			"temporaryError": true,
			"message":        "Could not save reading right now; please apologize and offer nurse callback.",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"recorded":            true,
		"reading_id":          readingID,
		"clinical_status":     clinicalStatus,
		"requires_escalation": requiresEscalation,
	})
}

func classifyReading(req recordReadingRequest) (status string, escalate bool, err error) {
	switch req.MetricType {
	case "blood_pressure":
		return classifyBloodPressure(req.Systolic, req.Diastolic)
	case "spo2":
		return classifySpO2(req.SpO2Percent)
	case "blood_glucose":
		return classifyBloodGlucose(req.GlucoseMgDL)
	default:
		return "", false, fmt.Errorf("unsupported metric_type %q", req.MetricType)
	}
}

func classifyBloodPressure(systolic, diastolic *int) (string, bool, error) {
	if systolic == nil || diastolic == nil {
		return "", false, errors.New("systolic and diastolic are required for blood_pressure")
	}
	sys, dia := *systolic, *diastolic
	if sys < 50 || sys > 300 || dia < 30 || dia > 200 {
		return "", false, fmt.Errorf("blood pressure %d/%d out of plausible range", sys, dia)
	}
	switch {
	case sys >= 180 || dia >= 120 || sys < 85:
		return "critical", true, nil
	case sys >= 140 || dia >= 90:
		return "elevated", false, nil
	default:
		return "normal", false, nil
	}
}

func classifySpO2(spo2Percent *int) (string, bool, error) {
	if spo2Percent == nil {
		return "", false, errors.New("spo2_percent is required for spo2")
	}
	spo2 := *spo2Percent
	if spo2 < 50 || spo2 > 100 {
		return "", false, fmt.Errorf("spo2 %d out of plausible range", spo2)
	}
	switch {
	case spo2 < 90:
		return "critical", true, nil
	case spo2 < 94:
		return "elevated", false, nil
	default:
		return "normal", false, nil
	}
}

func classifyBloodGlucose(glucoseMgDL *int) (string, bool, error) {
	if glucoseMgDL == nil {
		return "", false, errors.New("glucose_mg_dl is required for blood_glucose")
	}
	g := *glucoseMgDL
	if g < 20 || g > 800 {
		return "", false, fmt.Errorf("blood glucose %d out of plausible range", g)
	}
	switch {
	case g < 70 || g >= 300:
		return "critical", true, nil
	case g >= 200:
		return "elevated", false, nil
	default:
		return "normal", false, nil
	}
}

type scheduleCallbackRequest struct {
	PatientID       string `json:"patient_id"`
	ConversationID  string `json:"conversation_id,omitempty"`
	PreferredWindow string `json:"preferred_window"`
	Reason          string `json:"reason"`
}

func (h *Handler) handleScheduleCallback(w http.ResponseWriter, r *http.Request) {
	var req scheduleCallbackRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.PatientID == "" || req.PreferredWindow == "" || req.Reason == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"scheduled": false,
			"error":     "patient_id, preferred_window, and reason are required",
		})
		return
	}

	callbackID := "cb_" + uuid.NewString()[:8]
	cb := store.Callback{
		ID:              callbackID,
		PatientID:       req.PatientID,
		ConversationID:  req.ConversationID,
		PreferredWindow: req.PreferredWindow,
		Reason:          req.Reason,
		CreatedAt:       h.now(),
	}
	if err := h.store.InsertCallback(r.Context(), cb); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"scheduled":      false,
			"temporaryError": true,
			"message":        "Could not save callback window right now; provide the clinic callback number.",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"scheduled":        true,
		"callback_id":      callbackID,
		"preferred_window": req.PreferredWindow,
	})
}

type escalateSymptomRequest struct {
	PatientID       string `json:"patient_id"`
	ConversationID  string `json:"conversation_id,omitempty"`
	Severity        string `json:"severity"`
	SymptomsSummary string `json:"symptoms_summary"`
}

func (h *Handler) handleEscalateSymptom(w http.ResponseWriter, r *http.Request) {
	var req escalateSymptomRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.PatientID == "" || req.SymptomsSummary == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"escalated": false,
			"error":     "patient_id and symptoms_summary are required",
		})
		return
	}
	severity := req.Severity
	if severity != "urgent" && severity != "critical" {
		severity = "urgent"
	}

	escalationID := "esc_" + uuid.NewString()[:8]
	esc := store.Escalation{
		ID:              escalationID,
		PatientID:       req.PatientID,
		ConversationID:  req.ConversationID,
		Severity:        severity,
		SymptomsSummary: req.SymptomsSummary,
		TriageQueue:     "on_call_nurse",
		CreatedAt:       h.now(),
	}
	if err := h.store.InsertEscalation(r.Context(), esc); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"escalated":            false,
			"temporaryError":       true,
			"transfer_recommended": true,
			"message":              "Proceed with live transfer to on-call nurse immediately.",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"escalated":            true,
		"escalation_id":        escalationID,
		"triage_queue":         esc.TriageQueue,
		"transfer_recommended": true,
	})
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxToolBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": fmt.Sprintf("invalid JSON body: %v", err),
		})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
