package service

import (
	"context"
	"testing"
	"time"

	"github.com/arcticfreight/dispatch/internal/domain/berthing"
	"github.com/arcticfreight/dispatch/internal/domain/escort"
)

func newPendingSlot(t *testing.T, berth *BerthingService, slotID, voyageID string, maxLines int) {
	t.Helper()
	slot := berthing.NewSlot(slotID, voyageID, "PE-1",
		time.Now().Add(48*time.Hour), time.Now().Add(50*time.Hour), maxLines)
	if err := berth.CreateSlot(context.Background(), slot); err != nil {
		t.Fatalf("create slot %s: %v", slotID, err)
	}
}

func newProposedWindow(t *testing.T, escortSvc *EscortService, windowID, voyageID string) {
	t.Helper()
	w, err := escort.NewWindow(windowID, voyageID, time.Now().Add(12*time.Hour), time.Now().Add(18*time.Hour))
	if err != nil {
		t.Fatalf("new window: %v", err)
	}
	if err := escortSvc.CreateWindow(context.Background(), w); err != nil {
		t.Fatalf("create window %s: %v", windowID, err)
	}
}

// Once the ice escort window for a voyage is confirmed, the destination-port
// slots of that voyage must become lockable under rule three without any extra
// step.
func TestConfirmWindowMakesVoyageSlotsLockable(t *testing.T) {
	st := newTestStore()
	berth := NewBerthingService(st)
	escortSvc := NewEscortService(st, NewLoggingNotifier())
	ctx := context.Background()

	newProposedWindow(t, escortSvc, "WE-1", "VE1")
	newPendingSlot(t, berth, "SLE-1", "VE1", 2)

	if err := escortSvc.ConfirmWindow(ctx, "WE-1"); err != nil {
		t.Fatalf("confirm window: %v", err)
	}

	if err := berth.LockSlot(ctx, "SLE-1", "B-E1"); err != nil {
		t.Fatalf("locking the slot after the escort window was confirmed failed: %v", err)
	}
	slot, err := berth.GetSlot(ctx, "SLE-1")
	if err != nil {
		t.Fatalf("get slot: %v", err)
	}
	if slot.Status != berthing.SlotLocked {
		t.Fatalf("expected the slot to be locked, got %s", slot.Status)
	}
}

// Confirmation applies to every slot of the confirmed voyage and to no slot of
// another voyage.
func TestConfirmWindowAppliesToEveryVoyageSlotOnly(t *testing.T) {
	st := newTestStore()
	berth := NewBerthingService(st)
	escortSvc := NewEscortService(st, NewLoggingNotifier())
	ctx := context.Background()

	newProposedWindow(t, escortSvc, "WE-2", "VE2")
	newPendingSlot(t, berth, "SLE-2A", "VE2", 1)
	newPendingSlot(t, berth, "SLE-2B", "VE2", 1)
	newPendingSlot(t, berth, "SLE-OTHER", "VE3", 1)

	if err := escortSvc.ConfirmWindow(ctx, "WE-2"); err != nil {
		t.Fatalf("confirm window: %v", err)
	}

	for _, id := range []string{"SLE-2A", "SLE-2B"} {
		slot, err := berth.GetSlot(ctx, id)
		if err != nil {
			t.Fatalf("get slot %s: %v", id, err)
		}
		if !slot.EscortConfirmed {
			t.Errorf("slot %s of the confirmed voyage should carry the escort confirmation", id)
		}
	}
	other, err := berth.GetSlot(ctx, "SLE-OTHER")
	if err != nil {
		t.Fatalf("get slot SLE-OTHER: %v", err)
	}
	if other.EscortConfirmed {
		t.Error("a slot of another voyage must not be confirmed")
	}
	if err := berth.LockSlot(ctx, "SLE-OTHER", "B-E9"); err == nil {
		t.Error("locking a slot of an unconfirmed voyage must still be refused")
	}
}

// The escort window itself must end up confirmed, and a slot created after the
// confirmation still needs its own confirmation round.
func TestConfirmWindowRecordsWindowState(t *testing.T) {
	st := newTestStore()
	berth := NewBerthingService(st)
	escortSvc := NewEscortService(st, NewLoggingNotifier())
	ctx := context.Background()

	newProposedWindow(t, escortSvc, "WE-3", "VE4")
	if err := escortSvc.ConfirmWindow(ctx, "WE-3"); err != nil {
		t.Fatalf("confirm window: %v", err)
	}

	w, err := st.GetWindow(ctx, "WE-3")
	if err != nil {
		t.Fatalf("get window: %v", err)
	}
	if w.Status != escort.WindowConfirmed {
		t.Fatalf("expected a confirmed window, got %s", w.Status)
	}
	if w.ConfirmedAt == nil {
		t.Fatal("expected a confirmation timestamp")
	}

	// A slot registered after the confirmation round is not covered by it.
	newPendingSlot(t, berth, "SLE-LATE", "VE4", 1)
	late, err := berth.GetSlot(ctx, "SLE-LATE")
	if err != nil {
		t.Fatalf("get slot: %v", err)
	}
	if late.EscortConfirmed {
		t.Error("a slot registered after the confirmation round must not be pre-confirmed")
	}
}
