// Package store provides an in-memory, concurrency-safe implementation of the
// application Store port. Entities are deep-copied on save and load so callers
// cannot mutate stored state without explicitly persisting.
package store

import (
	"context"
	"errors"
	"sync"

	"github.com/arcticfreight/dispatch/internal/domain/berthing"
	"github.com/arcticfreight/dispatch/internal/domain/booking"
	"github.com/arcticfreight/dispatch/internal/domain/container"
	"github.com/arcticfreight/dispatch/internal/domain/escort"
	"github.com/arcticfreight/dispatch/internal/domain/port"
)

// ErrNotFound is returned when an entity cannot be located.
var ErrNotFound = errors.New("entity not found")

// MemoryStore is a thread-safe in-memory implementation of service.Store.
type MemoryStore struct {
	mu            sync.RWMutex
	bookings      map[string]*booking.Booking
	batches       map[string]*container.Batch
	batchesByBook map[string]string
	slots         map[string]*berthing.Slot
	windows       map[string]*escort.Window
	declarations  map[string]*port.Declaration
	reservations  map[string]*port.Reservation
}

// NewMemoryStore constructs an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		bookings:      make(map[string]*booking.Booking),
		batches:       make(map[string]*container.Batch),
		batchesByBook: make(map[string]string),
		slots:         make(map[string]*berthing.Slot),
		windows:       make(map[string]*escort.Window),
		declarations:  make(map[string]*port.Declaration),
		reservations:  make(map[string]*port.Reservation),
	}
}

// ---------------------------------------------------------------------------
// Bookings
// ---------------------------------------------------------------------------

func (s *MemoryStore) SaveBooking(_ context.Context, b *booking.Booking) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bookings[b.Number] = b.Clone()
	return nil
}

func (s *MemoryStore) GetBooking(_ context.Context, number string) (*booking.Booking, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.bookings[number]
	if !ok {
		return nil, ErrNotFound
	}
	return b.Clone(), nil
}

func (s *MemoryStore) ListBookingsByVoyage(_ context.Context, voyageID string) ([]*booking.Booking, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*booking.Booking, 0)
	for _, b := range s.bookings {
		if b.VoyageID == voyageID {
			out = append(out, b.Clone())
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Container batches
// ---------------------------------------------------------------------------

func (s *MemoryStore) SaveBatch(_ context.Context, b *container.Batch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batches[b.ID] = b.Clone()
	s.batchesByBook[b.BookingID] = b.ID
	return nil
}

func (s *MemoryStore) GetBatch(_ context.Context, id string) (*container.Batch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.batches[id]
	if !ok {
		return nil, ErrNotFound
	}
	return b.Clone(), nil
}

func (s *MemoryStore) GetBatchByBooking(_ context.Context, bookingNumber string) (*container.Batch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.batchesByBook[bookingNumber]
	if !ok {
		return nil, ErrNotFound
	}
	b, ok := s.batches[id]
	if !ok {
		return nil, ErrNotFound
	}
	return b.Clone(), nil
}

// ---------------------------------------------------------------------------
// Berthing slots
// ---------------------------------------------------------------------------

func (s *MemoryStore) SaveSlot(_ context.Context, sl *berthing.Slot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slots[sl.ID] = sl.Clone()
	return nil
}

func (s *MemoryStore) GetSlot(_ context.Context, id string) (*berthing.Slot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sl, ok := s.slots[id]
	if !ok {
		return nil, ErrNotFound
	}
	return sl.Clone(), nil
}

func (s *MemoryStore) ListSlotsByVoyage(_ context.Context, voyageID string) ([]*berthing.Slot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*berthing.Slot, 0)
	for _, sl := range s.slots {
		if sl.VoyageID == voyageID {
			out = append(out, sl.Clone())
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Escort windows
// ---------------------------------------------------------------------------

func (s *MemoryStore) SaveWindow(_ context.Context, w *escort.Window) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.windows[w.ID] = w.Clone()
	return nil
}

func (s *MemoryStore) GetWindow(_ context.Context, id string) (*escort.Window, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	w, ok := s.windows[id]
	if !ok {
		return nil, ErrNotFound
	}
	return w.Clone(), nil
}

func (s *MemoryStore) ListWindowsByVoyage(_ context.Context, voyageID string) ([]*escort.Window, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*escort.Window, 0)
	for _, w := range s.windows {
		if w.VoyageID == voyageID {
			out = append(out, w.Clone())
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Port declarations and reservations
// ---------------------------------------------------------------------------

func (s *MemoryStore) SaveDeclaration(_ context.Context, d *port.Declaration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.declarations[d.ID] = d.Clone()
	return nil
}

func (s *MemoryStore) ListDeclarationsByBooking(_ context.Context, bookingNumber string) ([]*port.Declaration, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*port.Declaration, 0)
	for _, d := range s.declarations {
		if d.BookingNumber == bookingNumber {
			out = append(out, d.Clone())
		}
	}
	return out, nil
}

func (s *MemoryStore) SaveReservation(_ context.Context, r *port.Reservation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reservations[r.ID] = r.Clone()
	return nil
}

func (s *MemoryStore) ListReservationsByBooking(_ context.Context, bookingNumber string) ([]*port.Reservation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*port.Reservation, 0)
	for _, r := range s.reservations {
		if r.BookingNumber == bookingNumber {
			out = append(out, r.Clone())
		}
	}
	return out, nil
}
