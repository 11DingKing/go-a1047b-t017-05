package service

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/arcticfreight/dispatch/internal/domain/booking"
	"github.com/arcticfreight/dispatch/internal/domain/container"
)

// Errors returned by allocation operations.
var (
	ErrQuotaInsufficient = errors.New("voyage capacity quota insufficient for booking")
	ErrCapacityExhausted = errors.New("voyage capacity exhausted")
)

// AllocationResult reports the outcome of attempting to allocate a booking.
type AllocationResult struct {
	BookingNumber string `json:"booking_number"`
	Allocated     bool   `json:"allocated"`
	Reason        string `json:"reason"`
}

// AllocationService handles booking submission, quota checking and peak-season
// capacity allocation under rule one.
type AllocationService struct {
	store Store
	mu    sync.Mutex
}

// NewAllocationService constructs an AllocationService.
func NewAllocationService(store Store) *AllocationService {
	return &AllocationService{store: store}
}

// SubmitRequest validates and persists a new draft booking request.
func (s *AllocationService) SubmitRequest(ctx context.Context, b *booking.Booking) error {
	if err := b.Validate(); err != nil {
		return err
	}
	return s.store.SaveBooking(ctx, b)
}

// CheckQuota validates a single booking against the voyage capacity (the
// quota-check step) and advances it to the quota-checked state.
func (s *AllocationService) CheckQuota(ctx context.Context, number string, voyageCapacity int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	b, err := s.store.GetBooking(ctx, number)
	if err != nil {
		return err
	}
	all, err := s.store.ListBookingsByVoyage(ctx, b.VoyageID)
	if err != nil {
		return err
	}
	used := 0
	for _, a := range all {
		if a.Number == b.Number {
			continue
		}
		if a.Status == booking.StatusAllocated || a.Status == booking.StatusQuotaChecked ||
			a.Status == booking.StatusLoaded || a.Status == booking.StatusInTransit {
			used += a.Volume
		}
	}
	if used+b.Volume > voyageCapacity {
		return ErrQuotaInsufficient
	}
	if err := b.Transition(booking.StatusQuotaChecked); err != nil {
		return err
	}
	return s.store.SaveBooking(ctx, b)
}

// AllocateCapacity processes all unallocated bookings for a voyage, sorting by
// rule one (delivery deadline then temperature sensitivity) and allocating from
// the remaining capacity atomically. The mutex serialises concurrent allocation
// so that competing shippers in the same window are resolved by priority
// without double-occupancy. Bookings in the draft state are first advanced
// through the quota-check step as part of the peak-season batch allocation.
func (s *AllocationService) AllocateCapacity(ctx context.Context, voyageID string, capacity int) ([]AllocationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	all, err := s.store.ListBookingsByVoyage(ctx, voyageID)
	if err != nil {
		return nil, err
	}

	allocated := 0
	pending := make([]*booking.Booking, 0)
	for _, b := range all {
		switch b.Status {
		case booking.StatusAllocated, booking.StatusLoaded, booking.StatusInTransit:
			allocated += b.Volume
		case booking.StatusDraft, booking.StatusQuotaChecked:
			pending = append(pending, b)
		}
	}

	sort.Slice(pending, func(i, j int) bool {
		return booking.PriorityLess(pending[i], pending[j])
	})

	remaining := capacity - allocated
	results := make([]AllocationResult, 0, len(pending))
	for _, b := range pending {
		if remaining < b.Volume {
			results = append(results, AllocationResult{
				BookingNumber: b.Number,
				Allocated:     false,
				Reason:        "capacity_exhausted",
			})
			continue
		}
		remaining -= b.Volume
		if err := s.advanceToAllocated(b); err != nil {
			return nil, err
		}
		if err := s.store.SaveBooking(ctx, b); err != nil {
			return nil, err
		}
		results = append(results, AllocationResult{BookingNumber: b.Number, Allocated: true})
	}
	return results, nil
}

// advanceToAllocated moves a booking from draft or quota-checked into the
// allocated state, honouring the state machine.
func (s *AllocationService) advanceToAllocated(b *booking.Booking) error {
	if b.Status == booking.StatusDraft {
		if err := b.Transition(booking.StatusQuotaChecked); err != nil {
			return err
		}
	}
	return b.Transition(booking.StatusAllocated)
}

// LoadBooking transitions an allocated booking to loaded, enforcing rule two:
// if the booking's container batch is frozen, loading is refused.
func (s *AllocationService) LoadBooking(ctx context.Context, number string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	b, err := s.store.GetBooking(ctx, number)
	if err != nil {
		return err
	}
	batch, err := s.store.GetBatchByBooking(ctx, number)
	if err == nil && batch.IsFrozen() {
		return container.ErrContainerFrozen
	}
	if err := b.Transition(booking.StatusLoaded); err != nil {
		return err
	}
	return s.store.SaveBooking(ctx, b)
}

// ListBookings returns all bookings for a voyage.
func (s *AllocationService) ListBookings(ctx context.Context, voyageID string) ([]*booking.Booking, error) {
	return s.store.ListBookingsByVoyage(ctx, voyageID)
}

// GetBooking retrieves a booking by number.
func (s *AllocationService) GetBooking(ctx context.Context, number string) (*booking.Booking, error) {
	return s.store.GetBooking(ctx, number)
}
