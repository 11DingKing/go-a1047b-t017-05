package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/arcticfreight/dispatch/internal/domain/booking"
	"github.com/arcticfreight/dispatch/internal/domain/port"
)

// Errors returned by reschedule operations.
var (
	ErrBookingNotFound = errors.New("booking not found")
)

// RescheduleRequest captures a port or delivery-date change.
type RescheduleRequest struct {
	BookingNumber string
	NewPortCode   string
	NewDeadline   *time.Time
}

// RescheduleService implements rule five: a port or date change must re-trigger
// the port declaration and destination-port reservation while preserving the
// original booking number.
type RescheduleService struct {
	store Store
	mu    sync.Mutex
}

// NewRescheduleService constructs a RescheduleService.
func NewRescheduleService(store Store) *RescheduleService {
	return &RescheduleService{store: store}
}

// Reschedule applies a port or date change. The original booking number is
// preserved and a fresh declaration and reservation are created. The operation
// is idempotent: rescheduling a booking that is already in the rescheduled
// state with identical parameters is a no-op.
func (s *RescheduleService) Reschedule(ctx context.Context, req RescheduleRequest) (*booking.Booking, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	b, err := s.store.GetBooking(ctx, req.BookingNumber)
	if err != nil {
		return nil, ErrBookingNotFound
	}

	// Idempotency: same destination port and no new deadline → no-op.
	if b.Status == booking.StatusRescheduled && req.NewPortCode == b.PortCode && req.NewDeadline == nil {
		return b, nil
	}

	if err := b.Transition(booking.StatusRescheduled); err != nil {
		return nil, err
	}
	if req.NewPortCode != "" {
		b.PortCode = req.NewPortCode
	}
	if req.NewDeadline != nil {
		b.DeliveryDeadline = *req.NewDeadline
	}
	if err := s.store.SaveBooking(ctx, b); err != nil {
		return nil, err
	}

	// Re-trigger declaration and destination-port reservation (rule five),
	// preserving the original booking number.
	now := time.Now().UnixNano()
	decl := port.NewDeclaration(
		fmt.Sprintf("DECL-%s-%d", b.Number, now),
		b.Number,
		b.PortCode,
	)
	decl.Submit()
	if err := s.store.SaveDeclaration(ctx, decl); err != nil {
		return nil, err
	}

	res := port.NewReservation(
		fmt.Sprintf("RES-%s-%d", b.Number, now),
		b.Number,
		b.PortCode,
	)
	res.Confirm()
	if err := s.store.SaveReservation(ctx, res); err != nil {
		return nil, err
	}

	return b, nil
}

// Declarations returns all declarations recorded for a booking.
func (s *RescheduleService) Declarations(ctx context.Context, bookingNumber string) ([]*port.Declaration, error) {
	return s.store.ListDeclarationsByBooking(ctx, bookingNumber)
}

// Reservations returns all reservations recorded for a booking.
func (s *RescheduleService) Reservations(ctx context.Context, bookingNumber string) ([]*port.Reservation, error) {
	return s.store.ListReservationsByBooking(ctx, bookingNumber)
}
