package dialer

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/elevenlabs"
	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

type fakeCaller struct {
	mu          sync.Mutex
	calls       int
	failFirstOf map[string]int
}

func (f *fakeCaller) PlaceTwilioOutboundCall(
	_ context.Context,
	req elevenlabs.OutboundCallRequest,
) (elevenlabs.OutboundCallResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if rem := f.failFirstOf[req.UserID]; rem > 0 {
		f.failFirstOf[req.UserID] = rem - 1
		return elevenlabs.OutboundCallResult{}, errors.New("transient 503")
	}
	return elevenlabs.OutboundCallResult{
		Success:        true,
		Message:        "ok",
		ConversationID: "conv_" + req.UserID,
		CallSID:        "CA_" + req.UserID,
	}, nil
}

func TestDialerEnforcesDNCQuietHoursAndRetries(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SeedDemoPatients(ctx); err != nil {
		t.Fatalf("SeedDemoPatients: %v", err)
	}

	patients, err := st.ListPatients(ctx)
	if err != nil {
		t.Fatalf("ListPatients: %v", err)
	}

	// 15:00 UTC == 10:00 EST (allowed), 09:00 CST (allowed), 07:00 PST (quiet hours -> skipped!).
	fixedNow := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	fake := &fakeCaller{
		failFirstOf: map[string]int{
			"pat_demo_002": 1, // Should succeed on retry #1.
		},
	}

	d := New(st, fake, Options{
		AgentID:          "agent_rpm_patient_checkin",
		PhoneNumberID:    "phnum_demo",
		Concurrency:      2,
		RatePerSec:       100,
		WindowStartHour:  8,
		WindowEndHour:    20,
		MaxRetries:       1,
		RetryBaseBackoff: 5 * time.Millisecond,
		Now:              func() time.Time { return fixedNow },
	})

	sum, err := d.DispatchPatients(ctx, patients)
	if err != nil {
		t.Fatalf("DispatchPatients: %v", err)
	}

	// pat_demo_001 (NY 10:00) -> dispatched
	// pat_demo_002 (CHI 09:00) -> retried once, dispatched
	// pat_demo_003 (LA 07:00) -> skipped_quiet_hours
	// pat_demo_004 (DNC) -> skipped_dnc
	if sum.Total != 4 || sum.Dispatched != 2 || sum.SkippedDNC != 1 || sum.SkippedQuietHours != 1 || sum.Failed != 0 {
		t.Fatalf("unexpected dialer summary: %+v", sum)
	}

	attempts, err := st.ListOutboundAttempts(ctx)
	if err != nil {
		t.Fatalf("ListOutboundAttempts: %v", err)
	}
	if len(attempts) != 4 {
		t.Fatalf("expected 4 attempt rows, got %d", len(attempts))
	}
}

func TestDialerRechecksCallingWindowAtWorkerDispatchTime(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	pat := store.Patient{
		ID:            "pat_edge_window",
		FirstName:     "Casey",
		PhoneE164:     "+12025550199",
		DateOfBirth:   "1960-01-01",
		Timezone:      "America/New_York",
		ProgramName:   "blood pressure monitoring",
		DeviceType:    "blood pressure cuff",
		ClinicName:    "Northstar Care Monitoring",
		CallbackPhone: "1-800-555-0142",
	}
	if err := st.UpsertPatient(ctx, pat); err != nil {
		t.Fatalf("UpsertPatient: %v", err)
	}

	// First call to Now (filter phase): 19:59 EST (allowed).
	// Second call to Now (worker dispatch): 20:01 EST (quiet hours -> must skip!).
	var mu sync.Mutex
	calls := 0
	nowFn := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return time.Date(2026, 12, 3, 0, 59, 0, 0, time.UTC) // 19:59 EST
		}
		return time.Date(2026, 12, 3, 1, 1, 0, 0, time.UTC) // 20:01 EST
	}

	fake := &fakeCaller{}
	d := New(st, fake, Options{
		AgentID:         "agent_rpm_patient_checkin",
		PhoneNumberID:   "phnum_demo",
		Concurrency:     1,
		RatePerSec:      100,
		WindowStartHour: 8,
		WindowEndHour:   20,
		Now:             nowFn,
	})

	sum, err := d.DispatchPatients(ctx, []store.Patient{pat})
	if err != nil {
		t.Fatalf("DispatchPatients: %v", err)
	}
	if sum.Dispatched != 0 || sum.SkippedQuietHours != 1 || fake.calls != 0 {
		t.Fatalf("expected worker to skip quiet hours at dispatch time, got sum=%+v calls=%d", sum, fake.calls)
	}
}
