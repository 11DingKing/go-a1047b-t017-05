// Package port models destination-port declaration and reservation records that
// must be re-triggered whenever a booking changes port or delivery date.
package port

import (
	"time"
)

// DeclarationStatus is the state of a port declaration.
type DeclarationStatus string

const (
	DeclarationPending   DeclarationStatus = "pending"
	DeclarationSubmitted DeclarationStatus = "submitted"
	DeclarationRejected  DeclarationStatus = "rejected"
)

// ReservationStatus is the state of a destination-port reservation.
type ReservationStatus string

const (
	ReservationPending   ReservationStatus = "pending"
	ReservationConfirmed ReservationStatus = "confirmed"
)

// Declaration records a port/customs declaration for a booking.
type Declaration struct {
	ID            string
	BookingNumber string
	PortCode      string
	Status        DeclarationStatus
	SubmittedAt   *time.Time
	CreatedAt     time.Time
}

// NewDeclaration constructs a pending declaration.
func NewDeclaration(id, bookingNumber, portCode string) *Declaration {
	return &Declaration{
		ID:            id,
		BookingNumber: bookingNumber,
		PortCode:      portCode,
		Status:        DeclarationPending,
		CreatedAt:     time.Now(),
	}
}

// Submit submits the declaration.
func (d *Declaration) Submit() {
	now := time.Now()
	d.Status = DeclarationSubmitted
	d.SubmittedAt = &now
}

// IsSubmitted reports whether the declaration has been submitted.
func (d *Declaration) IsSubmitted() bool {
	return d.Status == DeclarationSubmitted
}

// Reservation records a destination-port berthing reservation for a booking.
type Reservation struct {
	ID            string
	BookingNumber string
	PortCode      string
	Status        ReservationStatus
	ConfirmedAt   *time.Time
	CreatedAt     time.Time
}

// NewReservation constructs a pending reservation.
func NewReservation(id, bookingNumber, portCode string) *Reservation {
	return &Reservation{
		ID:            id,
		BookingNumber: bookingNumber,
		PortCode:      portCode,
		Status:        ReservationPending,
		CreatedAt:     time.Now(),
	}
}

// Confirm confirms the reservation.
func (r *Reservation) Confirm() {
	now := time.Now()
	r.Status = ReservationConfirmed
	r.ConfirmedAt = &now
}

// IsConfirmed reports whether the reservation has been confirmed.
func (r *Reservation) IsConfirmed() bool {
	return r.Status == ReservationConfirmed
}

// Clone returns a deep copy of the declaration.
func (d *Declaration) Clone() *Declaration {
	cp := *d
	if d.SubmittedAt != nil {
		t := *d.SubmittedAt
		cp.SubmittedAt = &t
	}
	return &cp
}

// Clone returns a deep copy of the reservation.
func (r *Reservation) Clone() *Reservation {
	cp := *r
	if r.ConfirmedAt != nil {
		t := *r.ConfirmedAt
		cp.ConfirmedAt = &t
	}
	return &cp
}
