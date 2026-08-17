// Package service orchestrates the Arctic freight dispatch workflow across the
// booking, container, berthing, escort and port domains. It defines the
// persistence port (Store), notification port (Notifier) and the application
// services that enforce the business rules and state flows.
package service

import (
	"context"
	"log"
	"sync"

	"github.com/arcticfreight/dispatch/internal/domain/berthing"
	"github.com/arcticfreight/dispatch/internal/domain/booking"
	"github.com/arcticfreight/dispatch/internal/domain/container"
	"github.com/arcticfreight/dispatch/internal/domain/escort"
	"github.com/arcticfreight/dispatch/internal/domain/port"
)

// Store is the persistence port implemented by the infrastructure layer.
type Store interface {
	// Bookings
	SaveBooking(ctx context.Context, b *booking.Booking) error
	GetBooking(ctx context.Context, number string) (*booking.Booking, error)
	ListBookingsByVoyage(ctx context.Context, voyageID string) ([]*booking.Booking, error)

	// Container batches
	SaveBatch(ctx context.Context, b *container.Batch) error
	GetBatch(ctx context.Context, id string) (*container.Batch, error)
	GetBatchByBooking(ctx context.Context, bookingNumber string) (*container.Batch, error)

	// Berthing slots
	SaveSlot(ctx context.Context, s *berthing.Slot) error
	GetSlot(ctx context.Context, id string) (*berthing.Slot, error)
	ListSlotsByVoyage(ctx context.Context, voyageID string) ([]*berthing.Slot, error)

	// Escort windows
	SaveWindow(ctx context.Context, w *escort.Window) error
	GetWindow(ctx context.Context, id string) (*escort.Window, error)
	ListWindowsByVoyage(ctx context.Context, voyageID string) ([]*escort.Window, error)

	// Port declarations and reservations
	SaveDeclaration(ctx context.Context, d *port.Declaration) error
	ListDeclarationsByBooking(ctx context.Context, bookingNumber string) ([]*port.Declaration, error)
	SaveReservation(ctx context.Context, r *port.Reservation) error
	ListReservationsByBooking(ctx context.Context, bookingNumber string) ([]*port.Reservation, error)
}

// Notifier sends disruption notifications to affected shippers.
type Notifier interface {
	Notify(shipperID, bookingNumber, message string)
}

// Notification captures a dispatched notification for inspection.
type Notification struct {
	ShipperID     string
	BookingNumber string
	Message       string
}

// LoggingNotifier records notifications in memory and logs them. It is safe
// for concurrent use.
type LoggingNotifier struct {
	mu   sync.Mutex
	sent []Notification
}

// NewLoggingNotifier constructs a new LoggingNotifier.
func NewLoggingNotifier() *LoggingNotifier {
	return &LoggingNotifier{}
}

// Notify records and logs a notification.
func (n *LoggingNotifier) Notify(shipperID, bookingNumber, message string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, Notification{ShipperID: shipperID, BookingNumber: bookingNumber, Message: message})
	log.Printf("[NOTIFY] shipper=%s booking=%s: %s", shipperID, bookingNumber, message)
}

// Sent returns a copy of all dispatched notifications.
func (n *LoggingNotifier) Sent() []Notification {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]Notification, len(n.sent))
	copy(out, n.sent)
	return out
}

// Reset clears recorded notifications (for test setup).
func (n *LoggingNotifier) Reset() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = nil
}
