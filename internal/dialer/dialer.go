package dialer

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/elevenlabs"
	"github.com/frankzvitale/elevenlabs-demo/internal/store"
	"github.com/google/uuid"
)

// Options tunes outbound dialer concurrency, pacing, calling window, and retries.
type Options struct {
	AgentID          string
	PhoneNumberID    string
	Concurrency      int
	RatePerSec       float64
	WindowStartHour  int
	WindowEndHour    int
	MaxRetries       int
	RetryBaseBackoff time.Duration
	PerCallTimeout   time.Duration
	Now              func() time.Time
}

// RunSummary summarizes a single outbound campaign dispatch pass.
type RunSummary struct {
	Total             int `json:"total"`
	Dispatched        int `json:"dispatched"`
	SkippedDNC        int `json:"skipped_dnc"`
	SkippedQuietHours int `json:"skipped_quiet_hours"`
	Failed            int `json:"failed"`
}

// Dialer paces individual HIPAA-safe ElevenLabs Twilio outbound calls.
// Batch calling does not support Zero Retention Mode, so HIPAA RPM workloads
// dispatch individual calls with local concurrency, rate, DNC, and quiet-hour gates.
type Dialer struct {
	store  *store.Store
	caller elevenlabs.OutboundCaller
	opts   Options
}

// New constructs a Dialer with safe defaults for unset option fields.
func New(st *store.Store, caller elevenlabs.OutboundCaller, opts Options) *Dialer {
	if opts.Concurrency < 1 {
		opts.Concurrency = 4
	}
	if opts.RatePerSec <= 0 {
		opts.RatePerSec = 2
	}
	if opts.WindowStartHour == 0 && opts.WindowEndHour == 0 {
		opts.WindowStartHour = 8
		opts.WindowEndHour = 20
	}
	if opts.MaxRetries < 0 {
		opts.MaxRetries = 0
	}
	if opts.RetryBaseBackoff <= 0 {
		opts.RetryBaseBackoff = 100 * time.Millisecond
	}
	if opts.PerCallTimeout <= 0 {
		opts.PerCallTimeout = 15 * time.Second
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Dialer{
		store:  st,
		caller: caller,
		opts:   opts,
	}
}

// DispatchPatients evaluates policy gates (DNC + local calling hours) and places outbound calls concurrently.
func (d *Dialer) DispatchPatients(ctx context.Context, patients []store.Patient) (RunSummary, error) {
	summary := RunSummary{Total: len(patients)}
	if len(patients) == 0 {
		return summary, nil
	}

	eligible, err := d.filterEligiblePatients(ctx, patients, &summary)
	if err != nil || len(eligible) == 0 {
		return summary, err
	}

	return d.dispatchEligible(ctx, eligible, summary)
}

func (d *Dialer) filterEligiblePatients(
	ctx context.Context,
	patients []store.Patient,
	summary *RunSummary,
) ([]store.Patient, error) {
	var eligible []store.Patient
	now := d.opts.Now()
	for _, pat := range patients {
		if pat.DNCOptOut {
			summary.SkippedDNC++
			if err := d.recordAttempt(ctx, pat.ID, "", "", "skipped_dnc", "patient opted out of automated calls", now); err != nil {
				return nil, err
			}
			continue
		}
		allowed, reason := d.withinCallingWindow(pat.Timezone, now)
		if !allowed {
			summary.SkippedQuietHours++
			if err := d.recordAttempt(ctx, pat.ID, "", "", "skipped_quiet_hours", reason, now); err != nil {
				return nil, err
			}
			continue
		}
		eligible = append(eligible, pat)
	}
	return eligible, nil
}

type dispatchState struct {
	mu       sync.Mutex
	summary  RunSummary
	firstErr error
}

func (s *dispatchState) record(attempt store.OutboundAttempt, persistErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch attempt.Status {
	case "dispatched":
		s.summary.Dispatched++
	case "skipped_quiet_hours":
		s.summary.SkippedQuietHours++
	default:
		s.summary.Failed++
	}
	if persistErr != nil && s.firstErr == nil {
		s.firstErr = persistErr
	}
}

func (d *Dialer) dispatchEligible(
	ctx context.Context,
	eligible []store.Patient,
	summary RunSummary,
) (RunSummary, error) {
	interval := max(time.Duration(float64(time.Second)/d.opts.RatePerSec), time.Millisecond)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	jobs := make(chan store.Patient)
	state := &dispatchState{summary: summary}
	var wg sync.WaitGroup

	workerCount := min(d.opts.Concurrency, len(eligible))
	for range workerCount {
		wg.Go(func() {
			d.runWorker(ctx, jobs, state)
		})
	}

	enqueueErr := enqueuePatients(ctx, eligible, ticker.C, jobs)
	close(jobs)
	wg.Wait()
	if enqueueErr != nil {
		return state.summary, enqueueErr
	}
	return state.summary, state.firstErr
}

func (d *Dialer) runWorker(ctx context.Context, jobs <-chan store.Patient, state *dispatchState) {
	for pat := range jobs {
		now := d.opts.Now()
		// Re-check calling window at dispatch time so long paced campaigns never cross into quiet hours.
		if allowed, reason := d.withinCallingWindow(pat.Timezone, now); !allowed {
			attempt := store.OutboundAttempt{
				ID:            "att_" + uuid.NewString()[:8],
				PatientID:     pat.ID,
				AgentID:       d.opts.AgentID,
				Status:        "skipped_quiet_hours",
				FailureReason: reason,
				AttemptedAt:   now,
			}
			err := d.store.RecordOutboundAttempt(ctx, attempt)
			state.record(attempt, err)
			continue
		}
		attempt := d.callWithRetries(ctx, pat)
		err := d.store.RecordOutboundAttempt(ctx, attempt)
		state.record(attempt, err)
	}
}

func enqueuePatients(
	ctx context.Context,
	eligible []store.Patient,
	ticks <-chan time.Time,
	jobs chan<- store.Patient,
) error {
	for idx, pat := range eligible {
		if idx > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticks:
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case jobs <- pat:
		}
	}
	return nil
}

func (d *Dialer) callWithRetries(ctx context.Context, pat store.Patient) store.OutboundAttempt {
	attempt := store.OutboundAttempt{
		ID:          "att_" + uuid.NewString()[:8],
		PatientID:   pat.ID,
		AgentID:     d.opts.AgentID,
		AttemptedAt: d.opts.Now(),
	}

	req := elevenlabs.OutboundCallRequest{
		AgentID:       d.opts.AgentID,
		PhoneNumberID: d.opts.PhoneNumberID,
		ToNumber:      pat.PhoneE164,
		UserID:        pat.ID,
		DynamicVariables: map[string]any{
			"patient_id":         pat.ID,
			"patient_first_name": pat.FirstName,
			"clinic_name":        pat.ClinicName,
			"program_name":       pat.ProgramName,
			"device_type":        pat.DeviceType,
			"missed_days":        strconv.Itoa(pat.MissedDays),
			"callback_phone":     pat.CallbackPhone,
		},
	}

	var lastErr error
	for try := 0; try <= d.opts.MaxRetries; try++ {
		if try > 0 {
			backoff := d.opts.RetryBaseBackoff * time.Duration(1<<(try-1))
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				attempt.Status = "failed"
				attempt.FailureReason = ctx.Err().Error()
				return attempt
			case <-timer.C:
			}
		}

		callCtx, cancel := context.WithTimeout(ctx, d.opts.PerCallTimeout)
		res, err := d.caller.PlaceTwilioOutboundCall(callCtx, req)
		cancel()
		if err == nil && res.Success {
			attempt.Status = "dispatched"
			attempt.ConversationID = res.ConversationID
			attempt.CallSID = res.CallSID
			return attempt
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("outbound call rejected: %s", res.Message)
		}
	}

	attempt.Status = "failed"
	if lastErr != nil {
		attempt.FailureReason = lastErr.Error()
	}
	return attempt
}

func (d *Dialer) withinCallingWindow(tzName string, now time.Time) (bool, string) {
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return false, fmt.Sprintf("invalid patient timezone %q", tzName)
	}
	local := now.In(loc)
	hour := local.Hour()
	if hour < d.opts.WindowStartHour || hour >= d.opts.WindowEndHour {
		return false, fmt.Sprintf("local time %s outside %02d:00-%02d:00 %s",
			local.Format("15:04"), d.opts.WindowStartHour, d.opts.WindowEndHour, tzName)
	}
	return true, ""
}

func (d *Dialer) recordAttempt(
	ctx context.Context,
	patientID, convID, callSID, status, reason string,
	ts time.Time,
) error {
	return d.store.RecordOutboundAttempt(ctx, store.OutboundAttempt{
		ID:             "att_" + uuid.NewString()[:8],
		PatientID:      patientID,
		AgentID:        d.opts.AgentID,
		ConversationID: convID,
		CallSID:        callSID,
		Status:         status,
		FailureReason:  reason,
		AttemptedAt:    ts,
	})
}
