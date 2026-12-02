package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a requested entity does not exist in SQLite.
var ErrNotFound = errors.New("record not found")

const schemaSQL = `
CREATE TABLE IF NOT EXISTS patients (
	id TEXT PRIMARY KEY,
	first_name TEXT NOT NULL,
	phone_e164 TEXT NOT NULL,
	date_of_birth TEXT NOT NULL,
	timezone TEXT NOT NULL,
	program_name TEXT NOT NULL,
	device_type TEXT NOT NULL,
	missed_days INTEGER NOT NULL DEFAULT 0,
	dnc_opt_out INTEGER NOT NULL DEFAULT 0,
	clinic_name TEXT NOT NULL,
	callback_phone TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS outbound_attempts (
	id TEXT PRIMARY KEY,
	patient_id TEXT NOT NULL,
	agent_id TEXT NOT NULL,
	conversation_id TEXT NOT NULL DEFAULT '',
	call_sid TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	failure_reason TEXT NOT NULL DEFAULT '',
	attempted_at TEXT NOT NULL,
	FOREIGN KEY (patient_id) REFERENCES patients(id)
);

CREATE TABLE IF NOT EXISTS call_records (
	conversation_id TEXT PRIMARY KEY,
	agent_id TEXT NOT NULL,
	patient_id TEXT NOT NULL DEFAULT '',
	event_type TEXT NOT NULL,
	status TEXT NOT NULL,
	call_duration_secs REAL NOT NULL DEFAULT 0,
	avg_turn_latency_ms REAL NOT NULL DEFAULT 0,
	p95_turn_latency_ms REAL NOT NULL DEFAULT 0,
	voicemail_detected INTEGER NOT NULL DEFAULT 0,
	voicemail_reason TEXT NOT NULL DEFAULT '',
	suspected_amd_false_positive INTEGER NOT NULL DEFAULT 0,
	escalated_to_nurse INTEGER NOT NULL DEFAULT 0,
	identity_verified INTEGER NOT NULL DEFAULT 0,
	call_outcome TEXT NOT NULL DEFAULT '',
	failure_reason TEXT NOT NULL DEFAULT '',
	tool_call_count INTEGER NOT NULL DEFAULT 0,
	tool_error_count INTEGER NOT NULL DEFAULT 0,
	eval_passed_count INTEGER NOT NULL DEFAULT 0,
	eval_total_count INTEGER NOT NULL DEFAULT 0,
	transcript_json TEXT NOT NULL DEFAULT '[]',
	analysis_json TEXT NOT NULL DEFAULT '{}',
	tool_calls_json TEXT NOT NULL DEFAULT '[]',
	received_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS rpm_readings (
	id TEXT PRIMARY KEY,
	patient_id TEXT NOT NULL,
	conversation_id TEXT NOT NULL DEFAULT '',
	metric_type TEXT NOT NULL,
	systolic INTEGER,
	diastolic INTEGER,
	heart_rate INTEGER,
	spo2_percent INTEGER,
	glucose_mg_dl INTEGER,
	clinical_status TEXT NOT NULL,
	requires_escalation INTEGER NOT NULL DEFAULT 0,
	notes TEXT NOT NULL DEFAULT '',
	recorded_at TEXT NOT NULL,
	FOREIGN KEY (patient_id) REFERENCES patients(id)
);

CREATE TABLE IF NOT EXISTS callbacks (
	id TEXT PRIMARY KEY,
	patient_id TEXT NOT NULL,
	conversation_id TEXT NOT NULL DEFAULT '',
	preferred_window TEXT NOT NULL,
	reason TEXT NOT NULL,
	created_at TEXT NOT NULL,
	FOREIGN KEY (patient_id) REFERENCES patients(id)
);

CREATE TABLE IF NOT EXISTS escalations (
	id TEXT PRIMARY KEY,
	patient_id TEXT NOT NULL,
	conversation_id TEXT NOT NULL DEFAULT '',
	severity TEXT NOT NULL,
	symptoms_summary TEXT NOT NULL,
	triage_queue TEXT NOT NULL,
	created_at TEXT NOT NULL,
	FOREIGN KEY (patient_id) REFERENCES patients(id)
);

CREATE INDEX IF NOT EXISTS idx_call_records_received_at ON call_records(received_at DESC);
CREATE INDEX IF NOT EXISTS idx_outbound_attempts_patient ON outbound_attempts(patient_id, attempted_at DESC);
`

// Store wraps SQLite persistence for patients, calls, readings, callbacks, and escalations.
type Store struct {
	db *sql.DB
}

// Patient represents a synthetic or enrolled RPM patient eligible for check-in outreach.
type Patient struct {
	ID            string
	FirstName     string
	PhoneE164     string
	DateOfBirth   string
	Timezone      string
	ProgramName   string
	DeviceType    string
	MissedDays    int
	DNCOptOut     bool
	ClinicName    string
	CallbackPhone string
	CreatedAt     time.Time
}

// OutboundAttempt records a dialer dispatch or policy skip decision.
type OutboundAttempt struct {
	ID             string
	PatientID      string
	AgentID        string
	ConversationID string
	CallSID        string
	Status         string
	FailureReason  string
	AttemptedAt    time.Time
}

// CallRecord stores an ingested ElevenLabs post-call webhook payload and derived operational metrics.
type CallRecord struct {
	ConversationID            string
	AgentID                   string
	PatientID                 string
	EventType                 string
	Status                    string
	CallDurationSecs          float64
	AvgTurnLatencyMS          float64
	P95TurnLatencyMS          float64
	VoicemailDetected         bool
	VoicemailReason           string
	SuspectedAMDFalsePositive bool
	EscalatedToNurse          bool
	IdentityVerified          bool
	CallOutcome               string
	FailureReason             string
	ToolCallCount             int
	ToolErrorCount            int
	EvalPassedCount           int
	EvalTotalCount            int
	TranscriptJSON            string
	AnalysisJSON              string
	ToolCallsJSON             string
	ReceivedAt                time.Time
}

// RPMReading stores a patient vital sign reading submitted during a call.
type RPMReading struct {
	ID                 string
	PatientID          string
	ConversationID     string
	MetricType         string
	Systolic           *int
	Diastolic          *int
	HeartRate          *int
	SpO2Percent        *int
	GlucoseMgDL        *int
	ClinicalStatus     string
	RequiresEscalation bool
	Notes              string
	RecordedAt         time.Time
}

// Callback records a patient's requested follow-up window.
type Callback struct {
	ID              string
	PatientID       string
	ConversationID  string
	PreferredWindow string
	Reason          string
	CreatedAt       time.Time
}

// Escalation records an urgent clinical symptom alert routed to nurse triage.
type Escalation struct {
	ID              string
	PatientID       string
	ConversationID  string
	Severity        string
	SymptomsSummary string
	TriageQueue     string
	CreatedAt       time.Time
}

// ReportSummary aggregates operational voice AI metrics across stored call records.
type ReportSummary struct {
	TotalCalls                int            `json:"total_calls"`
	CompletedCalls            int            `json:"completed_calls"`
	InitiationFailures        int            `json:"initiation_failures"`
	VoicemailCalls            int            `json:"voicemail_calls"`
	SuspectedAMDFalsePositive int            `json:"suspected_amd_false_positives"`
	HumanAnsweredCalls        int            `json:"human_answered_calls"`
	VerifiedCalls             int            `json:"verified_calls"`
	EscalatedCalls            int            `json:"escalated_calls"`
	AvgDurationSecs           float64        `json:"avg_duration_secs"`
	AvgTurnLatencyMS          float64        `json:"avg_turn_latency_ms"`
	MaxP95TurnLatencyMS       float64        `json:"max_p95_turn_latency_ms"`
	TotalToolCalls            int            `json:"total_tool_calls"`
	TotalToolErrors           int            `json:"total_tool_errors"`
	EvalPassed                int            `json:"eval_passed"`
	EvalTotal                 int            `json:"eval_total"`
	OutcomeCounts             map[string]int `json:"outcome_counts"`
	FailureReasonCounts       map[string]int `json:"failure_reason_counts"`
}

// Open initializes SQLite at dbPath (or ":memory:") and applies embedded schema migrations.
func Open(ctx context.Context, dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", dbPath, err)
	}
	// SQLite allows one writer at a time; a single pooled connection avoids SQLITE_BUSY under concurrent goroutines.
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
	}
	if dbPath != ":memory:" {
		pragmas = append(pragmas, "PRAGMA journal_mode = WAL;")
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply sqlite pragma %q: %w", p, err)
		}
	}

	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema migrations: %w", err)
	}

	return &Store{db: db}, nil
}

// Close releases the underlying SQLite connection.
func (s *Store) Close() error {
	return s.db.Close()
}

// UpsertPatient inserts or updates a patient record.
func (s *Store) UpsertPatient(ctx context.Context, p Patient) error {
	created := p.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO patients (
			id, first_name, phone_e164, date_of_birth, timezone,
			program_name, device_type, missed_days, dnc_opt_out,
			clinic_name, callback_phone, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			first_name = excluded.first_name,
			phone_e164 = excluded.phone_e164,
			date_of_birth = excluded.date_of_birth,
			timezone = excluded.timezone,
			program_name = excluded.program_name,
			device_type = excluded.device_type,
			missed_days = excluded.missed_days,
			dnc_opt_out = excluded.dnc_opt_out,
			clinic_name = excluded.clinic_name,
			callback_phone = excluded.callback_phone
	`,
		p.ID, p.FirstName, p.PhoneE164, p.DateOfBirth, p.Timezone,
		p.ProgramName, p.DeviceType, p.MissedDays, boolToInt(p.DNCOptOut),
		p.ClinicName, p.CallbackPhone, created.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("upsert patient %s: %w", p.ID, err)
	}
	return nil
}

// GetPatient fetches a patient by ID.
func (s *Store) GetPatient(ctx context.Context, patientID string) (Patient, error) {
	var (
		p       Patient
		dnc     int
		created string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, first_name, phone_e164, date_of_birth, timezone,
		       program_name, device_type, missed_days, dnc_opt_out,
		       clinic_name, callback_phone, created_at
		FROM patients
		WHERE id = ?
	`, patientID).Scan(
		&p.ID, &p.FirstName, &p.PhoneE164, &p.DateOfBirth, &p.Timezone,
		&p.ProgramName, &p.DeviceType, &p.MissedDays, &dnc,
		&p.ClinicName, &p.CallbackPhone, &created,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Patient{}, ErrNotFound
	}
	if err != nil {
		return Patient{}, fmt.Errorf("get patient %s: %w", patientID, err)
	}
	p.DNCOptOut = dnc != 0
	p.CreatedAt, _ = time.Parse(time.RFC3339, created)
	return p, nil
}

// ListPatients returns all stored patients ordered by ID.
func (s *Store) ListPatients(ctx context.Context) ([]Patient, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, first_name, phone_e164, date_of_birth, timezone,
		       program_name, device_type, missed_days, dnc_opt_out,
		       clinic_name, callback_phone, created_at
		FROM patients
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list patients: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Patient
	for rows.Next() {
		var (
			p       Patient
			dnc     int
			created string
		)
		if err := rows.Scan(
			&p.ID, &p.FirstName, &p.PhoneE164, &p.DateOfBirth, &p.Timezone,
			&p.ProgramName, &p.DeviceType, &p.MissedDays, &dnc,
			&p.ClinicName, &p.CallbackPhone, &created,
		); err != nil {
			return nil, fmt.Errorf("scan patient: %w", err)
		}
		p.DNCOptOut = dnc != 0
		p.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate patients: %w", err)
	}
	return out, nil
}

// SeedDemoPatients inserts synthetic non-PHI test patients for offline demos and simulations.
func (s *Store) SeedDemoPatients(ctx context.Context) error {
	now := time.Now().UTC()
	demo := []Patient{
		{
			ID:            "pat_demo_001",
			FirstName:     "Alex",
			PhoneE164:     "+12025550101",
			DateOfBirth:   "1958-04-12",
			Timezone:      "America/New_York",
			ProgramName:   "blood pressure monitoring",
			DeviceType:    "blood pressure cuff",
			MissedDays:    3,
			DNCOptOut:     false,
			ClinicName:    "Northstar Care Monitoring",
			CallbackPhone: "1-800-555-0142",
			CreatedAt:     now,
		},
		{
			ID:            "pat_demo_002",
			FirstName:     "Jordan",
			PhoneE164:     "+13125550102",
			DateOfBirth:   "1954-06-03",
			Timezone:      "America/Chicago",
			ProgramName:   "blood pressure monitoring",
			DeviceType:    "blood pressure cuff",
			MissedDays:    2,
			DNCOptOut:     false,
			ClinicName:    "Northstar Care Monitoring",
			CallbackPhone: "1-800-555-0142",
			CreatedAt:     now,
		},
		{
			ID:            "pat_demo_003",
			FirstName:     "Morgan",
			PhoneE164:     "+14155550103",
			DateOfBirth:   "1961-11-19",
			Timezone:      "America/Los_Angeles",
			ProgramName:   "oxygen saturation monitoring",
			DeviceType:    "pulse oximeter",
			MissedDays:    4,
			DNCOptOut:     false,
			ClinicName:    "Northstar Care Monitoring",
			CallbackPhone: "1-800-555-0142",
			CreatedAt:     now,
		},
		{
			ID:            "pat_demo_004",
			FirstName:     "Taylor",
			PhoneE164:     "+16175550104",
			DateOfBirth:   "1949-08-27",
			Timezone:      "America/New_York",
			ProgramName:   "glucose monitoring",
			DeviceType:    "glucometer",
			MissedDays:    5,
			DNCOptOut:     true,
			ClinicName:    "Northstar Care Monitoring",
			CallbackPhone: "1-800-555-0142",
			CreatedAt:     now,
		},
	}
	for _, p := range demo {
		if err := s.UpsertPatient(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// RecordOutboundAttempt saves a dialer attempt or policy skip record.
func (s *Store) RecordOutboundAttempt(ctx context.Context, a OutboundAttempt) error {
	attempted := a.AttemptedAt
	if attempted.IsZero() {
		attempted = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO outbound_attempts (
			id, patient_id, agent_id, conversation_id, call_sid,
			status, failure_reason, attempted_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`,
		a.ID, a.PatientID, a.AgentID, a.ConversationID, a.CallSID,
		a.Status, a.FailureReason, attempted.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("record outbound attempt %s: %w", a.ID, err)
	}
	return nil
}

// ListOutboundAttempts returns outbound attempt records ordered newest first.
func (s *Store) ListOutboundAttempts(ctx context.Context) ([]OutboundAttempt, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, patient_id, agent_id, conversation_id, call_sid,
		       status, failure_reason, attempted_at
		FROM outbound_attempts
		ORDER BY attempted_at DESC, id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list outbound attempts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []OutboundAttempt
	for rows.Next() {
		var (
			a  OutboundAttempt
			ts string
		)
		if err := rows.Scan(
			&a.ID, &a.PatientID, &a.AgentID, &a.ConversationID, &a.CallSID,
			&a.Status, &a.FailureReason, &ts,
		); err != nil {
			return nil, fmt.Errorf("scan outbound attempt: %w", err)
		}
		a.AttemptedAt, _ = time.Parse(time.RFC3339, ts)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate outbound attempts: %w", err)
	}
	return out, nil
}

// UpsertCallRecord idempotently stores an ElevenLabs post-call event keyed by conversation_id.
func (s *Store) UpsertCallRecord(ctx context.Context, r CallRecord) error {
	received := r.ReceivedAt
	if received.IsZero() {
		received = time.Now().UTC()
	}
	if r.TranscriptJSON == "" {
		r.TranscriptJSON = "[]"
	}
	if r.AnalysisJSON == "" {
		r.AnalysisJSON = "{}"
	}
	if r.ToolCallsJSON == "" {
		r.ToolCallsJSON = "[]"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO call_records (
			conversation_id, agent_id, patient_id, event_type, status,
			call_duration_secs, avg_turn_latency_ms, p95_turn_latency_ms,
			voicemail_detected, voicemail_reason, suspected_amd_false_positive,
			escalated_to_nurse, identity_verified, call_outcome, failure_reason,
			tool_call_count, tool_error_count, eval_passed_count, eval_total_count,
			transcript_json, analysis_json, tool_calls_json, received_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(conversation_id) DO UPDATE SET
			agent_id = excluded.agent_id,
			patient_id = CASE WHEN excluded.patient_id != '' THEN excluded.patient_id ELSE call_records.patient_id END,
			event_type = excluded.event_type,
			status = excluded.status,
			call_duration_secs = excluded.call_duration_secs,
			avg_turn_latency_ms = excluded.avg_turn_latency_ms,
			p95_turn_latency_ms = excluded.p95_turn_latency_ms,
			voicemail_detected = excluded.voicemail_detected,
			voicemail_reason = excluded.voicemail_reason,
			suspected_amd_false_positive = excluded.suspected_amd_false_positive,
			escalated_to_nurse = excluded.escalated_to_nurse,
			identity_verified = excluded.identity_verified,
			call_outcome = excluded.call_outcome,
			failure_reason = excluded.failure_reason,
			tool_call_count = excluded.tool_call_count,
			tool_error_count = excluded.tool_error_count,
			eval_passed_count = excluded.eval_passed_count,
			eval_total_count = excluded.eval_total_count,
			transcript_json = excluded.transcript_json,
			analysis_json = excluded.analysis_json,
			tool_calls_json = excluded.tool_calls_json,
			received_at = excluded.received_at
	`,
		r.ConversationID, r.AgentID, r.PatientID, r.EventType, r.Status,
		r.CallDurationSecs, r.AvgTurnLatencyMS, r.P95TurnLatencyMS,
		boolToInt(r.VoicemailDetected), r.VoicemailReason, boolToInt(r.SuspectedAMDFalsePositive),
		boolToInt(r.EscalatedToNurse), boolToInt(r.IdentityVerified), r.CallOutcome, r.FailureReason,
		r.ToolCallCount, r.ToolErrorCount, r.EvalPassedCount, r.EvalTotalCount,
		r.TranscriptJSON, r.AnalysisJSON, r.ToolCallsJSON, received.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("upsert call record %s: %w", r.ConversationID, err)
	}
	return nil
}

// GetCallRecord returns a single call record by conversation_id.
func (s *Store) GetCallRecord(ctx context.Context, conversationID string) (CallRecord, error) {
	var (
		r          CallRecord
		vm, amdFP  int
		esc, verif int
		ts         string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT conversation_id, agent_id, patient_id, event_type, status,
		       call_duration_secs, avg_turn_latency_ms, p95_turn_latency_ms,
		       voicemail_detected, voicemail_reason, suspected_amd_false_positive,
		       escalated_to_nurse, identity_verified, call_outcome, failure_reason,
		       tool_call_count, tool_error_count, eval_passed_count, eval_total_count,
		       transcript_json, analysis_json, tool_calls_json, received_at
		FROM call_records
		WHERE conversation_id = ?
	`, conversationID).Scan(
		&r.ConversationID, &r.AgentID, &r.PatientID, &r.EventType, &r.Status,
		&r.CallDurationSecs, &r.AvgTurnLatencyMS, &r.P95TurnLatencyMS,
		&vm, &r.VoicemailReason, &amdFP,
		&esc, &verif, &r.CallOutcome, &r.FailureReason,
		&r.ToolCallCount, &r.ToolErrorCount, &r.EvalPassedCount, &r.EvalTotalCount,
		&r.TranscriptJSON, &r.AnalysisJSON, &r.ToolCallsJSON, &ts,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return CallRecord{}, ErrNotFound
	}
	if err != nil {
		return CallRecord{}, fmt.Errorf("get call record %s: %w", conversationID, err)
	}
	r.VoicemailDetected = vm != 0
	r.SuspectedAMDFalsePositive = amdFP != 0
	r.EscalatedToNurse = esc != 0
	r.IdentityVerified = verif != 0
	r.ReceivedAt, _ = time.Parse(time.RFC3339, ts)
	return r, nil
}

// ListCallRecords returns recent call records ordered newest first.
func (s *Store) ListCallRecords(ctx context.Context, limit int) ([]CallRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT conversation_id, agent_id, patient_id, event_type, status,
		       call_duration_secs, avg_turn_latency_ms, p95_turn_latency_ms,
		       voicemail_detected, voicemail_reason, suspected_amd_false_positive,
		       escalated_to_nurse, identity_verified, call_outcome, failure_reason,
		       tool_call_count, tool_error_count, eval_passed_count, eval_total_count,
		       transcript_json, analysis_json, tool_calls_json, received_at
		FROM call_records
		ORDER BY received_at DESC, conversation_id ASC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("list call records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []CallRecord
	for rows.Next() {
		var (
			r          CallRecord
			vm, amdFP  int
			esc, verif int
			ts         string
		)
		if err := rows.Scan(
			&r.ConversationID, &r.AgentID, &r.PatientID, &r.EventType, &r.Status,
			&r.CallDurationSecs, &r.AvgTurnLatencyMS, &r.P95TurnLatencyMS,
			&vm, &r.VoicemailReason, &amdFP,
			&esc, &verif, &r.CallOutcome, &r.FailureReason,
			&r.ToolCallCount, &r.ToolErrorCount, &r.EvalPassedCount, &r.EvalTotalCount,
			&r.TranscriptJSON, &r.AnalysisJSON, &r.ToolCallsJSON, &ts,
		); err != nil {
			return nil, fmt.Errorf("scan call record: %w", err)
		}
		r.VoicemailDetected = vm != 0
		r.SuspectedAMDFalsePositive = amdFP != 0
		r.EscalatedToNurse = esc != 0
		r.IdentityVerified = verif != 0
		r.ReceivedAt, _ = time.Parse(time.RFC3339, ts)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate call records: %w", err)
	}
	return out, nil
}

// InsertReading saves a confirmed patient vital sign reading.
func (s *Store) InsertReading(ctx context.Context, r RPMReading) error {
	recorded := r.RecordedAt
	if recorded.IsZero() {
		recorded = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO rpm_readings (
			id, patient_id, conversation_id, metric_type,
			systolic, diastolic, heart_rate, spo2_percent, glucose_mg_dl,
			clinical_status, requires_escalation, notes, recorded_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		r.ID, r.PatientID, r.ConversationID, r.MetricType,
		r.Systolic, r.Diastolic, r.HeartRate, r.SpO2Percent, r.GlucoseMgDL,
		r.ClinicalStatus, boolToInt(r.RequiresEscalation), r.Notes,
		recorded.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("insert rpm reading %s: %w", r.ID, err)
	}
	return nil
}

// InsertCallback records a patient callback preference.
func (s *Store) InsertCallback(ctx context.Context, cb Callback) error {
	created := cb.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO callbacks (
			id, patient_id, conversation_id, preferred_window, reason, created_at
		) VALUES (?, ?, ?, ?, ?, ?)
	`,
		cb.ID, cb.PatientID, cb.ConversationID, cb.PreferredWindow, cb.Reason,
		created.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("insert callback %s: %w", cb.ID, err)
	}
	return nil
}

// InsertEscalation records an urgent clinical symptom alert.
func (s *Store) InsertEscalation(ctx context.Context, esc Escalation) error {
	created := esc.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO escalations (
			id, patient_id, conversation_id, severity, symptoms_summary, triage_queue, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)
	`,
		esc.ID, esc.PatientID, esc.ConversationID, esc.Severity, esc.SymptomsSummary, esc.TriageQueue,
		created.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("insert escalation %s: %w", esc.ID, err)
	}
	return nil
}

// QueryReportSummary computes operational voice AI KPIs across stored call records.
func (s *Store) QueryReportSummary(ctx context.Context) (ReportSummary, error) {
	records, err := s.ListCallRecords(ctx, 100000)
	if err != nil {
		return ReportSummary{}, err
	}

	acc := reportAccumulator{
		summary: ReportSummary{
			OutcomeCounts:       make(map[string]int),
			FailureReasonCounts: make(map[string]int),
		},
	}
	for _, r := range records {
		acc.add(r)
	}
	return acc.finalize(), nil
}

type reportAccumulator struct {
	summary      ReportSummary
	durationSum  float64
	latencySum   float64
	latencyCount int
}

func (a *reportAccumulator) add(r CallRecord) {
	a.summary.TotalCalls++
	a.summary.TotalToolCalls += r.ToolCallCount
	a.summary.TotalToolErrors += r.ToolErrorCount
	a.summary.EvalPassed += r.EvalPassedCount
	a.summary.EvalTotal += r.EvalTotalCount

	if r.EventType == "call_initiation_failure" || r.Status == "failed" {
		a.addFailure(r.FailureReason)
		return
	}
	a.addCompleted(r)
}

func (a *reportAccumulator) addFailure(reason string) {
	a.summary.InitiationFailures++
	if reason == "" {
		reason = "unknown"
	}
	a.summary.FailureReasonCounts[reason]++
}

func (a *reportAccumulator) addCompleted(r CallRecord) {
	a.summary.CompletedCalls++
	a.durationSum += r.CallDurationSecs
	if r.AvgTurnLatencyMS > 0 {
		a.latencySum += r.AvgTurnLatencyMS
		a.latencyCount++
	}
	a.summary.MaxP95TurnLatencyMS = max(a.summary.MaxP95TurnLatencyMS, r.P95TurnLatencyMS)
	if r.VoicemailDetected {
		a.summary.VoicemailCalls++
		if r.SuspectedAMDFalsePositive {
			a.summary.SuspectedAMDFalsePositive++
		}
	} else {
		a.summary.HumanAnsweredCalls++
	}
	if r.IdentityVerified {
		a.summary.VerifiedCalls++
	}
	if r.EscalatedToNurse {
		a.summary.EscalatedCalls++
	}
	outcome := r.CallOutcome
	if outcome == "" {
		outcome = "unspecified"
	}
	a.summary.OutcomeCounts[outcome]++
}

func (a *reportAccumulator) finalize() ReportSummary {
	if a.summary.CompletedCalls > 0 {
		a.summary.AvgDurationSecs = a.durationSum / float64(a.summary.CompletedCalls)
	}
	if a.latencyCount > 0 {
		a.summary.AvgTurnLatencyMS = a.latencySum / float64(a.latencyCount)
	}
	return a.summary
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
