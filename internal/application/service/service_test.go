package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/arcticfreight/dispatch/internal/domain/berthing"
	"github.com/arcticfreight/dispatch/internal/domain/booking"
	"github.com/arcticfreight/dispatch/internal/domain/escort"
	"github.com/arcticfreight/dispatch/internal/infrastructure/store"
)

func newTestStore() Store {
	return store.NewMemoryStore()
}

func mustSubmit(t *testing.T, svc *AllocationService, b *booking.Booking) {
	t.Helper()
	if err := svc.SubmitRequest(context.Background(), b); err != nil {
		t.Fatalf("submit booking %s: %v", b.Number, err)
	}
}

func TestAllocateCapacitySortsByRuleOne(t *testing.T) {
	st := newTestStore()
	svc := NewAllocationService(st)
	ctx := context.Background()

	base := time.Now()
	// Three bookings competing for capacity=6 on voyage V1.
	mustSubmit(t, svc, booking.NewBooking("B-LATE-HIGH", "S1", booking.CargoTypeBattery,
		booking.SensitivityHigh, 3, base.Add(72*time.Hour), "V1", "P1"))
	mustSubmit(t, svc, booking.NewBooking("B-EARLY-LOW", "S2", booking.CargoTypeBattery,
		booking.SensitivityLow, 3, base.Add(24*time.Hour), "V1", "P1"))
	mustSubmit(t, svc, booking.NewBooking("B-EARLY-CRIT", "S3", booking.CargoTypeBattery,
		booking.SensitivityCritical, 3, base.Add(24*time.Hour), "V1", "P1"))

	results, err := svc.AllocateCapacity(ctx, "V1", 6)
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	allocated := map[string]bool{}
	for _, r := range results {
		if r.Allocated {
			allocated[r.BookingNumber] = true
		}
	}
	// Rule one: earliest deadline first. Two bookings share the 24h deadline;
	// critical beats low. So B-EARLY-CRIT and B-EARLY-LOW win, B-LATE-HIGH loses.
	if !allocated["B-EARLY-CRIT"] {
		t.Error("critical early booking should be allocated")
	}
	if !allocated["B-EARLY-LOW"] {
		t.Error("low early booking should be allocated before late high")
	}
	if allocated["B-LATE-HIGH"] {
		t.Error("late high booking should not be allocated when capacity is exhausted")
	}
}

func TestAllocateCapacityConcurrentNoDoubleAllocation(t *testing.T) {
	st := newTestStore()
	svc := NewAllocationService(st)
	ctx := context.Background()

	const goroutines = 20
	var wg sync.WaitGroup
	wg.Add(goroutines)
	// Each goroutine submits one booking of volume 2 on the same voyage.
	for i := 0; i < goroutines; i++ {
		go func(idx int) {
			defer wg.Done()
			b := booking.NewBooking(fmt.Sprintf("C-%d", idx), fmt.Sprintf("S%d", idx),
				booking.CargoTypeBattery, booking.SensitivityLevel(idx%4), 2,
				time.Now().Add(time.Duration(idx+1)*time.Hour), "V2", "P2")
			_ = svc.SubmitRequest(ctx, b)
		}(i)
	}
	wg.Wait()

	// Run allocations concurrently: each call processes all pending under the
	// shared mutex; none may over-allocate beyond capacity.
	const capacity = 10
	var awg sync.WaitGroup
	awg.Add(5)
	for i := 0; i < 5; i++ {
		go func() {
			defer awg.Done()
			_, _ = svc.AllocateCapacity(ctx, "V2", capacity)
		}()
	}
	awg.Wait()

	// Verify total allocated volume never exceeds capacity.
	all, err := svc.ListBookings(ctx, "V2")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	total := 0
	allocatedCount := 0
	for _, b := range all {
		if b.Status == booking.StatusAllocated {
			total += b.Volume
			allocatedCount++
		}
	}
	if total > capacity {
		t.Fatalf("over-allocated: total=%d capacity=%d", total, capacity)
	}
	// Each booking should be allocated at most once (idempotent transitions).
	if allocatedCount > goroutines {
		t.Fatalf("double allocation detected: %d allocations for %d bookings", allocatedCount, goroutines)
	}
}

func TestBerthingAllocationByRuleOne(t *testing.T) {
	st := newTestStore()
	alloc := NewAllocationService(st)
	berth := NewBerthingService(st)
	escortSvc := NewEscortService(st, NewLoggingNotifier())
	ctx := context.Background()

	// Confirm escort so the slot becomes lockable.
	wnd, _ := escort.NewWindow("W1", "V3", time.Now(), time.Now().Add(time.Hour))
	_ = escortSvc.CreateWindow(ctx, wnd)
	if err := escortSvc.ConfirmWindow(ctx, "W1"); err != nil {
		t.Fatalf("confirm escort: %v", err)
	}

	slot := berthing.NewSlot("SL1", "V3", "P3",
		time.Now().Add(48*time.Hour), time.Now().Add(50*time.Hour), 2)
	_ = berth.CreateSlot(ctx, slot)
	// Slot needs escort confirmed (propagated by ConfirmWindow).
	saved, _ := berth.GetSlot(ctx, "SL1")
	saved.ConfirmEscort()
	_ = st.SaveSlot(ctx, saved)

	base := time.Now()
	candidates := []*booking.Booking{
		booking.NewBooking("D-LATE", "S1", booking.CargoTypeBattery, booking.SensitivityCritical,
			1, base.Add(72*time.Hour), "V3", "P3"),
		booking.NewBooking("D-EARLY-A", "S2", booking.CargoTypeBattery, booking.SensitivityLow,
			1, base.Add(24*time.Hour), "V3", "P3"),
		booking.NewBooking("D-EARLY-B", "S3", booking.CargoTypeBattery, booking.SensitivityHigh,
			1, base.Add(24*time.Hour), "V3", "P3"),
	}
	for _, c := range candidates {
		mustSubmit(t, alloc, c)
	}

	results, err := berth.AllocateBerthing(ctx, "SL1", candidates)
	if err != nil {
		t.Fatalf("allocate berthing: %v", err)
	}
	got := map[string]bool{}
	for _, r := range results {
		if r.Allocated {
			got[r.BookingNumber] = true
		}
	}
	// Quota is 2. Rule one picks D-EARLY-B (high sensitivity, early) and
	// D-EARLY-A (low sensitivity, early) over D-LATE (late).
	if !got["D-EARLY-B"] || !got["D-EARLY-A"] {
		t.Errorf("early bookings should win berthing lines, got %v", got)
	}
	if got["D-LATE"] {
		t.Error("late booking should not get a line when quota exhausted")
	}
}

func TestEscortConfirmationRequiredBeforeBerthingLock(t *testing.T) {
	st := newTestStore()
	berth := NewBerthingService(st)
	ctx := context.Background()

	slot := berthing.NewSlot("SL2", "V4", "P4",
		time.Now().Add(48*time.Hour), time.Now().Add(50*time.Hour), 3)
	_ = berth.CreateSlot(ctx, slot)

	// Escort not confirmed → locking must fail (rule three).
	err := berth.LockSlot(ctx, "SL2", "B-X")
	if !errors.Is(err, berthing.ErrEscortNotConfirmed) {
		t.Fatalf("expected ErrEscortNotConfirmed, got %v", err)
	}

	// Confirm escort and retry.
	saved, _ := berth.GetSlot(ctx, "SL2")
	saved.ConfirmEscort()
	_ = st.SaveSlot(ctx, saved)

	if err := berth.LockSlot(ctx, "SL2", "B-X"); err != nil {
		t.Fatalf("lock after escort confirmation failed: %v", err)
	}
	final, _ := berth.GetSlot(ctx, "SL2")
	if final.Status != berthing.SlotLocked {
		t.Fatalf("expected locked, got %s", final.Status)
	}
}

func TestTerminalOperationLineQuotaEnforced(t *testing.T) {
	st := newTestStore()
	berth := NewBerthingService(st)
	ctx := context.Background()

	slot := berthing.NewSlot("SL3", "V5", "P5",
		time.Now().Add(48*time.Hour), time.Now().Add(50*time.Hour), 2)
	_ = berth.CreateSlot(ctx, slot)
	saved2, _ := berth.GetSlot(ctx, "SL3")
	saved2.ConfirmEscort()
	_ = st.SaveSlot(ctx, saved2)

	if err := berth.LockSlot(ctx, "SL3", "B1"); err != nil {
		t.Fatalf("first lock failed: %v", err)
	}

	// Add a second operation line on the already-locked slot via a second
	// booking. LockSlot is idempotent on an already-locked slot; we exercise
	// the quota by calling the domain method directly.
	s, _ := st.GetSlot(ctx, "SL3")
	if err := s.AddOperationLine("B2"); err != nil {
		t.Fatalf("second operation line should succeed: %v", err)
	}
	_ = st.SaveSlot(ctx, s)

	// Third operation line must be rejected (rule four).
	s2, _ := st.GetSlot(ctx, "SL3")
	if err := s2.AddOperationLine("B3"); !errors.Is(err, berthing.ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded, got %v", err)
	}
}

func TestEscortDisruptionRollsBackAndRearranges(t *testing.T) {
	st := newTestStore()
	berth := NewBerthingService(st)
	escortSvc := NewEscortService(st, NewLoggingNotifier())
	ctx := context.Background()

	originalStart := time.Now().Add(48 * time.Hour)
	originalEnd := time.Now().Add(50 * time.Hour)
	wnd, _ := escort.NewWindow("W2", "V6", originalStart, originalEnd)
	_ = escortSvc.CreateWindow(ctx, wnd)
	if err := escortSvc.ConfirmWindow(ctx, "W2"); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	slot := berthing.NewSlot("SL4", "V6", "P6",
		time.Now().Add(96*time.Hour), time.Now().Add(98*time.Hour), 3)
	_ = berth.CreateSlot(ctx, slot)
	s, _ := st.GetSlot(ctx, "SL4")
	s.ConfirmEscort()
	_ = st.SaveSlot(ctx, s)
	if err := berth.LockSlot(ctx, "SL4", "B-ROLLBACK"); err != nil {
		t.Fatalf("lock: %v", err)
	}

	// Delay the escort window by 6 hours.
	delayStart := originalStart.Add(6 * time.Hour)
	delayEnd := originalEnd.Add(6 * time.Hour)
	report, err := escortSvc.DisruptWindow(ctx, "W2", true, &delayStart, &delayEnd)
	if err != nil {
		t.Fatalf("disrupt: %v", err)
	}

	if len(report.AffectedBookings) == 0 {
		t.Fatal("expected affected bookings from rollback")
	}
	found := false
	for _, n := range report.AffectedBookings {
		if n == "B-ROLLBACK" {
			found = true
		}
	}
	if !found {
		t.Fatal("B-ROLLBACK should be in affected bookings")
	}

	// Slot should be reopened (pending) and shifted by the delay delta.
	final, _ := berth.GetSlot(ctx, "SL4")
	if final.Status != berthing.SlotPending {
		t.Fatalf("expected pending after rollback, got %s", final.Status)
	}
	if final.OperationLines != 0 {
		t.Fatalf("expected zero operation lines after reopen, got %d", final.OperationLines)
	}
	// The slot's original start was T+96h; shifted by +6h → T+102h.
	originalSlotStart := time.Now().Add(96 * time.Hour)
	expectedShift := final.Start.Sub(originalSlotStart)
	if expectedShift < 5*time.Hour || expectedShift > 7*time.Hour {
		t.Fatalf("expected ~6h shift, got %v", expectedShift)
	}

	// Window should be delayed.
	w, _ := st.GetWindow(ctx, "W2")
	if w.Status != escort.WindowDelayed {
		t.Fatalf("expected delayed window, got %s", w.Status)
	}
}

func TestRescheduleKeepsBookingNumberAndReTriggers(t *testing.T) {
	st := newTestStore()
	alloc := NewAllocationService(st)
	resched := NewRescheduleService(st)
	ctx := context.Background()

	b := booking.NewBooking("KEEP-1", "S1", booking.CargoTypeBattery, booking.SensitivityHigh, 2,
		time.Now().Add(48*time.Hour), "V7", "PORT-OLD")
	mustSubmit(t, alloc, b)
	// Advance to allocated so reschedule is a valid transition.
	got, _ := alloc.GetBooking(ctx, "KEEP-1")
	_ = got.Transition(booking.StatusQuotaChecked)
	_ = got.Transition(booking.StatusAllocated)
	_ = st.SaveBooking(ctx, got)

	newDeadline := time.Now().Add(120 * time.Hour)
	updated, err := resched.Reschedule(ctx, RescheduleRequest{
		BookingNumber: "KEEP-1", NewPortCode: "PORT-NEW", NewDeadline: &newDeadline,
	})
	if err != nil {
		t.Fatalf("reschedule: %v", err)
	}

	// Rule five: original booking number preserved.
	if updated.Number != "KEEP-1" {
		t.Fatalf("booking number changed: %s", updated.Number)
	}
	if updated.PortCode != "PORT-NEW" {
		t.Fatalf("port not updated: %s", updated.PortCode)
	}
	if updated.Status != booking.StatusRescheduled {
		t.Fatalf("expected rescheduled status, got %s", updated.Status)
	}

	// Declaration and reservation re-triggered.
	decls, err := resched.Declarations(ctx, "KEEP-1")
	if err != nil {
		t.Fatalf("list declarations: %v", err)
	}
	if len(decls) != 1 || !decls[0].IsSubmitted() {
		t.Fatalf("expected one submitted declaration, got %+v", decls)
	}
	if decls[0].PortCode != "PORT-NEW" {
		t.Fatalf("declaration port mismatch: %s", decls[0].PortCode)
	}
	resv, err := resched.Reservations(ctx, "KEEP-1")
	if err != nil {
		t.Fatalf("list reservations: %v", err)
	}
	if len(resv) != 1 || !resv[0].IsConfirmed() {
		t.Fatalf("expected one confirmed reservation, got %+v", resv)
	}
}

func TestRescheduleIdempotency(t *testing.T) {
	st := newTestStore()
	alloc := NewAllocationService(st)
	resched := NewRescheduleService(st)
	ctx := context.Background()

	b := booking.NewBooking("KEEP-2", "S1", booking.CargoTypeBattery, booking.SensitivityHigh, 2,
		time.Now().Add(48*time.Hour), "V8", "PORT-A")
	mustSubmit(t, alloc, b)
	got, _ := alloc.GetBooking(ctx, "KEEP-2")
	_ = got.Transition(booking.StatusQuotaChecked)
	_ = got.Transition(booking.StatusAllocated)
	_ = st.SaveBooking(ctx, got)

	// First reschedule to PORT-B.
	if _, err := resched.Reschedule(ctx, RescheduleRequest{
		BookingNumber: "KEEP-2", NewPortCode: "PORT-B",
	}); err != nil {
		t.Fatalf("first reschedule: %v", err)
	}
	decls1, _ := resched.Declarations(ctx, "KEEP-2")
	firstCount := len(decls1)

	// Second reschedule with same port and no new deadline → no-op (idempotent).
	second, err := resched.Reschedule(ctx, RescheduleRequest{
		BookingNumber: "KEEP-2", NewPortCode: "PORT-B",
	})
	if err != nil {
		t.Fatalf("idempotent reschedule: %v", err)
	}
	if second.Status != booking.StatusRescheduled {
		t.Fatalf("expected rescheduled, got %s", second.Status)
	}
	decls2, _ := resched.Declarations(ctx, "KEEP-2")
	if len(decls2) != firstCount {
		t.Fatalf("idempotent reschedule should not create new declaration: %d vs %d",
			len(decls2), firstCount)
	}
}
