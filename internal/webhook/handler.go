package webhook

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/elevenlabs"
	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

const (
	PathPostCall        = "/webhooks/elevenlabs/post-call"
	maxWebhookBodyBytes = 10 << 20 // 10 MiB to accommodate base64 post_call_audio payloads.
)

// Handler receives, verifies, and persists ElevenLabs post-call webhooks (HIPAA ZRM conduit).
type Handler struct {
	store  *store.Store
	secret string
	logger *slog.Logger
	now    func() time.Time
}

// NewHandler creates a post-call webhook handler verifying signatures with secret.
func NewHandler(st *store.Store, secret string, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		store:  st,
		secret: secret,
		logger: logger,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

// Register mounts the post-call webhook endpoint onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST "+PathPostCall, h.handlePostCall)
}

func (h *Handler) handlePostCall(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "request body too large"})
		return
	}

	sigHeader := r.Header.Get("ElevenLabs-Signature")
	event, err := elevenlabs.VerifyWebhookEvent(rawBody, sigHeader, h.secret)
	if err != nil {
		h.logger.Warn("rejected elevenlabs webhook signature", "error", err)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid webhook signature"})
		return
	}

	eventType := stringField(event, "type")
	data := mapField(event, "data")
	if eventType == "" || len(data) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing event type or data"})
		return
	}

	switch eventType {
	case "post_call_transcription":
		rec, err := parseTranscriptionEvent(data, h.now())
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		if err := h.store.UpsertCallRecord(r.Context(), rec); err != nil {
			h.logger.Error("persist transcription webhook", "conversation_id", rec.ConversationID, "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to store call record"})
			return
		}
		h.logger.Info("ingested post_call_transcription",
			"conversation_id", rec.ConversationID,
			"outcome", rec.CallOutcome,
			"voicemail", rec.VoicemailDetected,
			"amd_fp_suspect", rec.SuspectedAMDFalsePositive,
			"escalated", rec.EscalatedToNurse,
		)

	case "call_initiation_failure":
		rec, err := parseFailureEvent(data, h.now())
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		if err := h.store.UpsertCallRecord(r.Context(), rec); err != nil {
			h.logger.Error("persist call_initiation_failure", "conversation_id", rec.ConversationID, "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to store failure record"})
			return
		}
		h.logger.Warn("ingested call_initiation_failure",
			"conversation_id", rec.ConversationID,
			"failure_reason", rec.FailureReason,
		)

	case "post_call_audio":
		// Under HIPAA Zero Retention Mode, callers may optionally route audio to encrypted object storage.
		// Log receipt metadata only; never log raw audio bytes.
		h.logger.Info("acknowledged post_call_audio",
			"conversation_id", stringField(data, "conversation_id"),
			"agent_id", stringField(data, "agent_id"),
		)

	default:
		h.logger.Info("ignored unhandled elevenlabs webhook event", "type", eventType)
	}

	writeJSON(w, http.StatusOK, map[string]any{"status": "received", "type": eventType})
}

func parseTranscriptionEvent(data map[string]any, now time.Time) (store.CallRecord, error) {
	convID := stringField(data, "conversation_id")
	if convID == "" {
		return store.CallRecord{}, fmt.Errorf("missing data.conversation_id")
	}

	meta := mapField(data, "metadata")
	analysis := mapField(data, "analysis")
	initData := mapField(data, "conversation_initiation_client_data")
	dynVars := mapField(initData, "dynamic_variables")
	transcript := sliceField(data, "transcript")

	var (
		latencies     []float64
		toolCalls     []map[string]any
		toolErrCount  int
		userTurns     int
		humanPhrases  int
		vmDetected    bool
		vmReason      string
		escalatedTool bool
	)

	for _, item := range transcript {
		turn, ok := item.(map[string]any)
		if !ok {
			continue
		}
		role := stringField(turn, "role")
		msg := strings.ToLower(stringField(turn, "message"))
		if role == "user" && strings.TrimSpace(msg) != "" {
			userTurns++
			if looksInteractiveHuman(msg) {
				humanPhrases++
			}
		}
		if lat := extractTurnLatencyMS(turn); lat > 0 {
			latencies = append(latencies, lat)
		}
		for _, tcItem := range sliceField(turn, "tool_calls") {
			tc, ok := tcItem.(map[string]any)
			if !ok {
				continue
			}
			toolCalls = append(toolCalls, tc)
			toolName := stringField(tc, "tool_name")
			if toolName == "voicemail_detection" {
				vmDetected = true
			}
			if toolName == "escalate_urgent_symptom" || toolName == "transfer_to_number" {
				escalatedTool = true
			}
		}
		for _, trItem := range sliceField(turn, "tool_results") {
			tr, ok := trItem.(map[string]any)
			if !ok {
				continue
			}
			if boolField(tr, "is_error") {
				toolErrCount++
			}
			if stringField(tr, "tool_name") == "voicemail_detection" {
				vmDetected = true
				if reason := stringField(tr, "result_value"); reason != "" {
					vmReason = reason
				}
			}
		}
	}

	dataCollection := mapField(analysis, "data_collection_results")
	identityVerified := extractDataCollectionBool(dataCollection, "identity_verified")
	escalatedDC := extractDataCollectionBool(dataCollection, "escalated_to_nurse")
	vmDC := extractDataCollectionBool(dataCollection, "voicemail_left")
	callOutcome := extractDataCollectionString(dataCollection, "call_outcome")

	if vmDC {
		vmDetected = true
	}
	if vmDetected && callOutcome == "" {
		callOutcome = "voicemail_left"
	}

	evalResults := mapField(analysis, "evaluation_criteria_results")
	evalPassed, evalTotal := countEvaluations(evalResults)

	duration := floatField(meta, "call_duration_secs")
	// Heuristic to catch voicemail false positives during support tuning:
	// triggering voicemail detection after >= 2 interactive human turns or > 25s with human speech.
	suspectedAMDFP := vmDetected && ((userTurns >= 2 && humanPhrases >= 1) || (duration > 25 && humanPhrases >= 1))

	transcriptBytes, _ := json.Marshal(transcript)
	analysisBytes, _ := json.Marshal(analysis)
	toolCallsBytes, _ := json.Marshal(toolCalls)

	return store.CallRecord{
		ConversationID:            convID,
		AgentID:                   stringField(data, "agent_id"),
		PatientID:                 stringField(dynVars, "patient_id"),
		EventType:                 "post_call_transcription",
		Status:                    defaultString(stringField(data, "status"), "done"),
		CallDurationSecs:          duration,
		AvgTurnLatencyMS:          mean(latencies),
		P95TurnLatencyMS:          percentile(latencies, 0.95),
		VoicemailDetected:         vmDetected,
		VoicemailReason:           vmReason,
		SuspectedAMDFalsePositive: suspectedAMDFP,
		EscalatedToNurse:          escalatedTool || escalatedDC,
		IdentityVerified:          identityVerified,
		CallOutcome:               callOutcome,
		ToolCallCount:             len(toolCalls),
		ToolErrorCount:            toolErrCount,
		EvalPassedCount:           evalPassed,
		EvalTotalCount:            evalTotal,
		TranscriptJSON:            string(transcriptBytes),
		AnalysisJSON:              string(analysisBytes),
		ToolCallsJSON:             string(toolCallsBytes),
		ReceivedAt:                now,
	}, nil
}

func parseFailureEvent(data map[string]any, now time.Time) (store.CallRecord, error) {
	convID := stringField(data, "conversation_id")
	if convID == "" {
		return store.CallRecord{}, fmt.Errorf("missing data.conversation_id")
	}
	meta := mapField(data, "metadata")
	body := mapField(meta, "body")
	reason := stringField(data, "failure_reason")
	if reason == "" {
		reason = defaultString(stringField(body, "CallStatus"), "call_initiation_failed")
	}
	analysisBytes, _ := json.Marshal(meta)

	return store.CallRecord{
		ConversationID: convID,
		AgentID:        stringField(data, "agent_id"),
		EventType:      "call_initiation_failure",
		Status:         "failed",
		FailureReason:  reason,
		CallOutcome:    "initiation_failure",
		AnalysisJSON:   string(analysisBytes),
		ReceivedAt:     now,
	}, nil
}

func looksInteractiveHuman(msg string) bool {
	if strings.Contains(msg, "leave a message") ||
		strings.Contains(msg, "after the beep") ||
		strings.Contains(msg, "after the tone") ||
		strings.Contains(msg, "voicemail") ||
		strings.Contains(msg, "not available") {
		return false
	}
	return strings.Contains(msg, "hello") ||
		strings.Contains(msg, "who is this") ||
		strings.Contains(msg, "speaking") ||
		strings.Contains(msg, "yes") ||
		strings.Contains(msg, "hold on")
}

func extractTurnLatencyMS(turn map[string]any) float64 {
	if v := floatField(turn, "turn_latency_ms"); v > 0 {
		return v
	}
	metrics := mapField(turn, "conversation_turn_metrics")
	convMetrics := mapField(metrics, "metrics")
	if ttfb := mapField(convMetrics, "convai_llm_service_ttfb"); len(ttfb) > 0 {
		return floatField(ttfb, "elapsed_time") * 1000
	}
	return 0
}

func extractDataCollectionBool(dc map[string]any, key string) bool {
	entry := mapField(dc, key)
	if len(entry) == 0 {
		return false
	}
	switch v := entry["value"].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	default:
		return false
	}
}

func extractDataCollectionString(dc map[string]any, key string) string {
	entry := mapField(dc, key)
	if len(entry) == 0 {
		return ""
	}
	if s, ok := entry["value"].(string); ok {
		return s
	}
	return ""
}

func countEvaluations(evals map[string]any) (passed, total int) {
	for _, raw := range evals {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		total++
		if strings.EqualFold(stringField(m, "result"), "success") {
			passed++
		}
	}
	return passed, total
}

func mean(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	var sum float64
	for _, v := range vals {
		sum += v
	}
	return math.Round((sum/float64(len(vals)))*10) / 10
}

func percentile(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	idx := int(math.Ceil(p*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return math.Round(cp[idx]*10) / 10
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func boolField(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	if b, ok := m[key].(bool); ok {
		return b
	}
	return false
}

func floatField(m map[string]any, key string) float64 {
	if m == nil {
		return 0
	}
	if f, ok := m[key].(float64); ok {
		return f
	}
	return 0
}

func mapField(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	if sub, ok := m[key].(map[string]any); ok {
		return sub
	}
	return nil
}

func sliceField(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	if s, ok := m[key].([]any); ok {
		return s
	}
	return nil
}

func defaultString(val, fallback string) string {
	if val != "" {
		return val
	}
	return fallback
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
