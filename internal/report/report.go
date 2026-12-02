package report

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

// FormatMarkdown renders a Slack-ready operational KPI summary for healthcare RPM voice operations.
func FormatMarkdown(s store.ReportSummary) string {
	var b strings.Builder
	b.WriteString("# RPM Voice AI Operational Report\n\n")
	if s.TotalCalls == 0 {
		b.WriteString("No calls recorded yet.\n")
		return b.String()
	}

	fmt.Fprintf(&b, "- **Total Calls:** %d (Completed: %d, Initiation Failures: %d)\n",
		s.TotalCalls, s.CompletedCalls, s.InitiationFailures)
	fmt.Fprintf(&b, "- **Human Answer Rate:** %s (%d/%d completed)\n",
		pct(s.HumanAnsweredCalls, s.CompletedCalls), s.HumanAnsweredCalls, s.CompletedCalls)
	fmt.Fprintf(&b, "- **Voicemail Rate:** %s (%d/%d completed; suspected AMD false positives: %d)\n",
		pct(s.VoicemailCalls, s.CompletedCalls), s.VoicemailCalls, s.CompletedCalls, s.SuspectedAMDFalsePositive)
	fmt.Fprintf(&b, "- **Identity Verification Rate (Human Calls):** %s (%d/%d)\n",
		pct(s.VerifiedCalls, s.HumanAnsweredCalls), s.VerifiedCalls, s.HumanAnsweredCalls)
	fmt.Fprintf(&b, "- **Clinical Nurse Escalations:** %d (%s of human calls)\n",
		s.EscalatedCalls, pct(s.EscalatedCalls, s.HumanAnsweredCalls))
	fmt.Fprintf(&b, "- **Avg Duration:** %.1fs | **Avg Turn Latency:** %.0fms | **Max p95 Latency:** %.0fms\n",
		s.AvgDurationSecs, s.AvgTurnLatencyMS, s.MaxP95TurnLatencyMS)
	fmt.Fprintf(&b, "- **Tool Error Rate:** %s (%d/%d tool calls)\n",
		pct(s.TotalToolErrors, s.TotalToolCalls), s.TotalToolErrors, s.TotalToolCalls)
	fmt.Fprintf(&b, "- **Evaluation Pass Rate:** %s (%d/%d criteria)\n",
		pct(s.EvalPassed, s.EvalTotal), s.EvalPassed, s.EvalTotal)

	if len(s.OutcomeCounts) > 0 {
		b.WriteString("\n## Outcomes\n\n")
		for _, k := range sortedKeys(s.OutcomeCounts) {
			fmt.Fprintf(&b, "- `%s`: %d\n", k, s.OutcomeCounts[k])
		}
	}
	if len(s.FailureReasonCounts) > 0 {
		b.WriteString("\n## Call Initiation Failures\n\n")
		for _, k := range sortedKeys(s.FailureReasonCounts) {
			fmt.Fprintf(&b, "- `%s`: %d\n", k, s.FailureReasonCounts[k])
		}
	}

	return b.String()
}

// FormatJSON marshals the operational summary as pretty-printed JSON.
func FormatJSON(s store.ReportSummary) (string, error) {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw) + "\n", nil
}

// FormatCSV exports row-level call records for spreadsheet or ad-hoc SQL/Python analysis.
func FormatCSV(records []store.CallRecord) (string, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{
		"conversation_id",
		"agent_id",
		"patient_id",
		"event_type",
		"status",
		"call_outcome",
		"call_duration_secs",
		"avg_turn_latency_ms",
		"p95_turn_latency_ms",
		"voicemail_detected",
		"suspected_amd_false_positive",
		"identity_verified",
		"escalated_to_nurse",
		"tool_call_count",
		"tool_error_count",
		"eval_passed_count",
		"eval_total_count",
		"failure_reason",
		"received_at",
	}
	if err := w.Write(header); err != nil {
		return "", err
	}
	for _, r := range records {
		row := []string{
			r.ConversationID,
			r.AgentID,
			r.PatientID,
			r.EventType,
			r.Status,
			r.CallOutcome,
			fmt.Sprintf("%.1f", r.CallDurationSecs),
			fmt.Sprintf("%.1f", r.AvgTurnLatencyMS),
			fmt.Sprintf("%.1f", r.P95TurnLatencyMS),
			strconv.FormatBool(r.VoicemailDetected),
			strconv.FormatBool(r.SuspectedAMDFalsePositive),
			strconv.FormatBool(r.IdentityVerified),
			strconv.FormatBool(r.EscalatedToNurse),
			strconv.Itoa(r.ToolCallCount),
			strconv.Itoa(r.ToolErrorCount),
			strconv.Itoa(r.EvalPassedCount),
			strconv.Itoa(r.EvalTotalCount),
			r.FailureReason,
			r.ReceivedAt.UTC().Format(time.RFC3339),
		}
		if err := w.Write(row); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func pct(num, denom int) string {
	if denom == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.1f%%", (float64(num)/float64(denom))*100)
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
