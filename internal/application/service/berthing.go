package service

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/arcticfreight/dispatch/internal/domain/berthing"
	"github.com/arcticfreight/dispatch/internal/domain/booking"
	"github.com/arcticfreight/dispatch/internal/domain/container"
)

// Errors returned by berthing operations.
var (
	ErrSlotNotFound = errors.New("berthing slot not found")
)

// BerthingService manages destination-port slot creation, locking and the
// concurrent competition for operation lines.
type BerthingService struct {
	store Store
	mu    sync.Mutex
}

// NewBerthingService constructs a BerthingService.
func NewBerthingService(store Store) *BerthingService {
	return &BerthingService{store: store}
}

// CreateSlot persists a pending berthing slot.
func (s *BerthingService) CreateSlot(ctx context.Context, slot *berthing.Slot) error {
	return s.store.SaveSlot(ctx, slot)
}

// LockSlot locks a berthing slot for a single booking. It enforces rule two
// (the booking's container must not be frozen), rule three (the escort window
// must be confirmed) and rule four (the terminal operation-line quota).
func (s *BerthingService) LockSlot(ctx context.Context, slotID, bookingNumber string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	slot, err := s.store.GetSlot(ctx, slotID)
	if err != nil {
		return ErrSlotNotFound
	}

	// Rule two: a frozen container blocks loading/berthing operations.
	batch, err := s.store.GetBatchByBooking(ctx, bookingNumber)
	if err == nil && batch.IsFrozen() {
		return container.ErrContainerFrozen
	}

	if err := slot.Lock(slot.EscortConfirmed); err != nil {
		return err
	}
	if err := slot.AddOperationLine(bookingNumber); err != nil {
		// Roll back the lock if the quota is exceeded.
		_ = slot.Release()
		return err
	}
	return s.store.SaveSlot(ctx, slot)
}

// AllocateBerthing resolves concurrent competition for operation lines on a
// single slot. Candidates are sorted by rule one and assigned up to the
// terminal quota. The slot must already have the escort confirmed (rule three).
func (s *BerthingService) AllocateBerthing(ctx context.Context, slotID string, candidates []*booking.Booking) ([]AllocationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	slot, err := s.store.GetSlot(ctx, slotID)
	if err != nil {
		return nil, ErrSlotNotFound
	}

	// Filter out candidates whose container is frozen (rule two).
	eligible := make([]*booking.Booking, 0, len(candidates))
	for _, c := range candidates {
		batch, err := s.store.GetBatchByBooking(ctx, c.Number)
		if err == nil && batch.IsFrozen() {
			continue
		}
		eligible = append(eligible, c)
	}

	// Rule one: sort by delivery deadline then temperature sensitivity.
	sort.Slice(eligible, func(i, j int) bool {
		return booking.PriorityLess(eligible[i], eligible[j])
	})

	if err := slot.Lock(slot.EscortConfirmed); err != nil {
		return nil, err
	}

	results := make([]AllocationResult, 0, len(eligible))
	for _, b := range eligible {
		if err := slot.AddOperationLine(b.Number); err != nil {
			results = append(results, AllocationResult{
				BookingNumber: b.Number, Allocated: false, Reason: "quota_exceeded",
			})
			continue
		}
		b.BerthID = slotID
		_ = s.store.SaveBooking(ctx, b)
		results = append(results, AllocationResult{BookingNumber: b.Number, Allocated: true})
	}
	if err := s.store.SaveSlot(ctx, slot); err != nil {
		return nil, err
	}
	return results, nil
}

// GetSlot retrieves a slot by id.
func (s *BerthingService) GetSlot(ctx context.Context, slotID string) (*berthing.Slot, error) {
	return s.store.GetSlot(ctx, slotID)
}
