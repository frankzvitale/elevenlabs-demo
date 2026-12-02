package triage

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

// IsAnomaly reports whether a call needs support engineer triage attention.
func IsAnomaly(r store.CallRecord) bool {
	return len(anomalyFlags(r)) > 0
}

// FilterAnomalies returns only call records that require triage attention.
func FilterAnomalies(records []store.CallRecord) []store.CallRecord {
	var out []store.CallRecord
	for _, r := range records {
		if IsAnomaly(r) {
			out = append(out, r)
		}
	}
	return out
}

// FormatCallMarkdown renders a Slack-ready incident triage breakdown for a single conversation.
func FormatCallMarkdown(r store.CallRecord) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Call Triage: `%s`\n\n", r.ConversationID)

	if flags := anomalyFlags(r); len(flags) > 0 {
		fmt.Fprintf(&b, "**Attention flags:** %s\n\n", strings.Join(flags, ", "))
	}

	fmt.Fprintf(&b, "- **Agent:** `%s`\n", r.AgentID)
	if r.PatientID != "" {
		fmt.Fprintf(&b, "- **Patient ID:** `%s`\n", r.PatientID)
	}
	fmt.Fprintf(&b, "- **Event / Status:** `%s` / `%s`\n", r.EventType, r.Status)
	fmt.Fprintf(&b, "- **Outcome:** `%s`\n", fallback(r.CallOutcome, "unspecified"))
	fmt.Fprintf(&b, "- **Duration:** %.1fs | **Latency:** avg %.0fms / p95 %.0fms\n",
		r.CallDurationSecs, r.AvgTurnLatencyMS, r.P95TurnLatencyMS)
	fmt.Fprintf(&b, "- **Identity Verified:** %t | **Escalated to Nurse:** %t\n",
		r.IdentityVerified, r.EscalatedToNurse)
	fmt.Fprintf(&b, "- **Voicemail Detected:** %t", r.VoicemailDetected)
	if r.VoicemailReason != "" {
		fmt.Fprintf(&b, " (reason: `%s`)", r.VoicemailReason)
	}
	if r.SuspectedAMDFalsePositive {
		b.WriteString(" **[SUSPECTED FALSE POSITIVE]**")
	}
	b.WriteString("\n")
	if r.FailureReason != "" {
		fmt.Fprintf(&b, "- **Failure Reason:** `%s`\n", r.FailureReason)
	}
	fmt.Fprintf(&b, "- **Tools:** %d calls (%d errors) | **Evaluations:** %d/%d passed\n",
		r.ToolCallCount, r.ToolErrorCount, r.EvalPassedCount, r.EvalTotalCount)
	fmt.Fprintf(&b, "- **Ingested At:** %s\n", r.ReceivedAt.UTC().Format(time.RFC3339))

	if evals := parseEvalCriteria(r.AnalysisJSON); len(evals) > 0 {
		b.WriteString("\n### Evaluation Criteria\n\n")
		for _, ev := range evals {
			fmt.Fprintf(&b, "- `%s`: **%s**\n", ev.Name, ev.Result)
		}
	}

	if turns := parseTranscriptTurns(r.TranscriptJSON); len(turns) > 0 {
		b.WriteString("\n### Transcript Timeline\n\n")
		for idx, turn := range turns {
			latStr := ""
			if turn.LatencyMS > 0 {
				latStr = fmt.Sprintf(" (%.0fms)", turn.LatencyMS)
			}
			fmt.Fprintf(&b, "%d. **%s**%s: %s\n", idx+1, turn.Role, latStr, turn.Summary)
		}
	}

	return b.String()
}

// FormatCallListMarkdown renders a compact table of recent or anomalous calls for Slack/CLI review.
func FormatCallListMarkdown(records []store.CallRecord, anomaliesOnly bool) string {
	var filtered []store.CallRecord
	for _, r := range records {
		if anomaliesOnly && !IsAnomaly(r) {
			continue
		}
		filtered = append(filtered, r)
	}

	if len(filtered) == 0 {
		if anomaliesOnly {
			return "No anomalous calls found.\n"
		}
		return "No call records found.\n"
	}

	var b strings.Builder
	b.WriteString("| Conversation ID | Status | Outcome | Duration | p95 Latency | Flags |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	for _, r := range filtered {
		flags := strings.Join(anomalyFlags(r), ", ")
		if flags == "" {
			flags = "ok"
		}
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | %.1fs | %.0fms | %s |\n",
			r.ConversationID, r.Status, fallback(r.CallOutcome, "-"),
			r.CallDurationSecs, r.P95TurnLatencyMS, flags)
	}
	return b.String()
}

func anomalyFlags(r store.CallRecord) []string {
	var flags []string
	if r.EventType == "call_initiation_failure" || r.Status == "failed" {
		flags = append(flags, "initiation_failure")
	}
	if r.SuspectedAMDFalsePositive {
		flags = append(flags, "amd_false_positive_suspect")
	}
	if r.EscalatedToNurse {
		flags = append(flags, "clinical_escalation")
	}
	if r.ToolErrorCount > 0 {
		flags = append(flags, fmt.Sprintf("tool_errors=%d", r.ToolErrorCount))
	}
	if r.EvalTotalCount > 0 && r.EvalPassedCount < r.EvalTotalCount {
		flags = append(flags, fmt.Sprintf("eval_failed=%d/%d", r.EvalTotalCount-r.EvalPassedCount, r.EvalTotalCount))
	}
	return flags
}

type evalEntry struct {
	Name   string
	Result string
}

func parseEvalCriteria(analysisJSON string) []evalEntry {
	var analysis map[string]any
	if err := json.Unmarshal([]byte(analysisJSON), &analysis); err != nil {
		return nil
	}
	rawEvals, ok := analysis["evaluation_criteria_results"].(map[string]any)
	if !ok {
		return nil
	}
	keys := make([]string, 0, len(rawEvals))
	for k := range rawEvals {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	out := make([]evalEntry, 0, len(keys))
	for _, k := range keys {
		m, ok := rawEvals[k].(map[string]any)
		if !ok {
			continue
		}
		res, _ := m["result"].(string)
		out = append(out, evalEntry{Name: k, Result: fallback(res, "unknown")})
	}
	return out
}

type transcriptTurn struct {
	Role      string
	LatencyMS float64
	Summary   string
}

func parseTranscriptTurns(transcriptJSON string) []transcriptTurn {
	var raw []map[string]any
	if err := json.Unmarshal([]byte(transcriptJSON), &raw); err != nil {
		return nil
	}
	var out []transcriptTurn
	for _, item := range raw {
		if turn, ok := parseSingleTurn(item); ok {
			out = append(out, turn)
		}
	}
	return out
}

func parseSingleTurn(item map[string]any) (transcriptTurn, bool) {
	role, _ := item["role"].(string)
	msg, _ := item["message"].(string)
	lat := extractTurnLatencyMS(item)

	summary := formatTurnSummary(strings.TrimSpace(msg), extractToolNames(item["tool_calls"]))
	if summary == "" {
		return transcriptTurn{}, false
	}
	return transcriptTurn{
		Role:      fallback(role, "unknown"),
		LatencyMS: lat,
		Summary:   summary,
	}, true
}

func extractTurnLatencyMS(turn map[string]any) float64 {
	if v, ok := turn["turn_latency_ms"].(float64); ok && v > 0 {
		return v
	}
	metrics, ok := turn["conversation_turn_metrics"].(map[string]any)
	if !ok {
		return 0
	}
	inner, ok := metrics["metrics"].(map[string]any)
	if !ok {
		return 0
	}
	ttfb, ok := inner["convai_llm_service_ttfb"].(map[string]any)
	if !ok {
		return 0
	}
	if elapsed, ok := ttfb["elapsed_time"].(float64); ok && elapsed > 0 {
		return elapsed * 1000
	}
	return 0
}

func extractToolNames(raw any) []string {
	tcs, ok := raw.([]any)
	if !ok {
		return nil
	}
	var names []string
	for _, tcRaw := range tcs {
		tc, ok := tcRaw.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := tc["tool_name"].(string); ok && name != "" {
			names = append(names, name)
		}
	}
	return names
}

func formatTurnSummary(msg string, toolNames []string) string {
	if len(toolNames) == 0 {
		return msg
	}
	toolTag := "[tools: " + strings.Join(toolNames, ", ") + "]"
	if msg == "" {
		return toolTag
	}
	return msg + " " + toolTag
}

func fallback(v, def string) string {
	if v != "" {
		return v
	}
	return def
}
