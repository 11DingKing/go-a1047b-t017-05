package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/arcticfreight/dispatch/internal/domain/berthing"
	"github.com/arcticfreight/dispatch/internal/domain/escort"
)

// DisruptionReport summarises the effects of an escort disruption.
type DisruptionReport struct {
	WindowID         string
	AffectedBookings []string
	NotifiedShippers []string
	NewWindowStart   *time.Time
}

// EscortService orchestrates ice-zone escort window confirmation and the
// rollback / re-arrangement flow triggered by disruptions.
type EscortService struct {
	store    Store
	notifier Notifier
	mu       sync.Mutex
}

// NewEscortService constructs an EscortService.
func NewEscortService(store Store, notifier Notifier) *EscortService {
	return &EscortService{store: store, notifier: notifier}
}

// CreateWindow persists a proposed escort window.
func (s *EscortService) CreateWindow(ctx context.Context, w *escort.Window) error {
	return s.store.SaveWindow(ctx, w)
}

// ConfirmWindow confirms an escort window and propagates the confirmation to
// all pending berthing slots for the voyage so they become eligible for
// locking under rule three.
func (s *EscortService) ConfirmWindow(ctx context.Context, windowID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	w, err := s.store.GetWindow(ctx, windowID)
	if err != nil {
		return err
	}
	if err := w.Confirm(); err != nil {
		return err
	}
	if err := s.store.SaveWindow(ctx, w); err != nil {
		return err
	}

	slots, err := s.store.ListSlotsByVoyage(ctx, w.VoyageID)
	if err != nil {
		return err
	}
	for _, slot := range slots {
		if slot.Status == berthing.SlotPending {
			slot.ConfirmEscort()
			if err := s.store.SaveSlot(ctx, slot); err != nil {
				return err
			}
		}
	}
	return nil
}

// DisruptWindow handles an escort cancellation or delay. It rolls back all
// locked berthing slots for the voyage, re-arranges them by the new window,
// and notifies affected shippers to reschedule (failure recovery).
func (s *EscortService) DisruptWindow(ctx context.Context, windowID string, delayed bool, newStart, newEnd *time.Time) (*DisruptionReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	w, err := s.store.GetWindow(ctx, windowID)
	if err != nil {
		return nil, err
	}
	if err := w.Disrupt(delayed, newStart, newEnd); err != nil {
		return nil, err
	}
	if err := s.store.SaveWindow(ctx, w); err != nil {
		return nil, err
	}

	slots, err := s.store.ListSlotsByVoyage(ctx, w.VoyageID)
	if err != nil {
		return nil, err
	}

	report := &DisruptionReport{WindowID: windowID}
	affected := make([]string, 0)
	lockedSlots := make([]*berthing.Slot, 0)

	// Roll back all locked slots and collect affected bookings.
	for _, slot := range slots {
		if slot.Status == berthing.SlotLocked {
			if err := slot.Release(); err != nil {
				return nil, err
			}
			affected = append(affected, slot.BookingNumbers...)
			if err := s.store.SaveSlot(ctx, slot); err != nil {
				return nil, err
			}
			lockedSlots = append(lockedSlots, slot)
		}
	}

	// Re-arrange: reopen slots and, for delays, shift their windows by the
	// escort delay delta so the plan stays internally consistent.
	delta := w.DelayDelta()
	for _, slot := range lockedSlots {
		slot.Reopen()
		if delayed {
			slot.Shift(delta)
		}
		if err := s.store.SaveSlot(ctx, slot); err != nil {
			return nil, err
		}
	}

	// Re-confirm escort on reopened slots when the new window is a delay so
	// they can be re-locked without a fresh confirmation round.
	if delayed {
		for _, slot := range lockedSlots {
			slot.ConfirmEscort()
			if err := s.store.SaveSlot(ctx, slot); err != nil {
				return nil, err
			}
		}
	}

	report.AffectedBookings = affected
	if delayed {
		start := w.Start.Add(delta)
		report.NewWindowStart = &start
	}

	// Notify affected shippers (deduplicated).
	seen := make(map[string]bool)
	for _, num := range affected {
		b, err := s.store.GetBooking(ctx, num)
		if err != nil {
			continue
		}
		if !seen[b.ShipperID] {
			seen[b.ShipperID] = true
			msg := "berthing slot rolled back due to escort cancellation; please reschedule"
			if delayed {
				msg = fmt.Sprintf("berthing rescheduled due to escort delay; new window starts %s",
					startFormatted(report.NewWindowStart))
			}
			s.notifier.Notify(b.ShipperID, b.Number, msg)
			report.NotifiedShippers = append(report.NotifiedShippers, b.ShipperID)
		}
	}

	return report, nil
}

func startFormatted(t *time.Time) string {
	if t == nil {
		return "unknown"
	}
	return t.Format(time.RFC3339)
}
