// Package berthing models destination-port berthing slots and the terminal
// operation-line quotas that constrain single-ship single-slot work.
package berthing

import (
	"errors"
	"time"
)

// SlotStatus is the state of a berthing slot.
type SlotStatus string

const (
	SlotPending  SlotStatus = "pending"
	SlotLocked   SlotStatus = "locked"
	SlotReleased SlotStatus = "released"
)

// Errors returned by berthing operations.
var (
	ErrEscortNotConfirmed = errors.New("ice escort window not confirmed; cannot lock berthing slot")
	ErrSlotAlreadyLocked  = errors.New("berthing slot already locked")
	ErrSlotNotLocked      = errors.New("berthing slot is not locked")
	ErrQuotaExceeded      = errors.New("terminal operation line quota exceeded")
	ErrSlotReleased       = errors.New("berthing slot has been released")
)

// Slot represents a destination-port berthing time window for a single ship.
type Slot struct {
	ID                string
	VoyageID          string
	PortCode          string
	Start             time.Time
	End               time.Time
	MaxOperationLines int
	OperationLines    int
	Status            SlotStatus
	EscortConfirmed   bool
	BookingNumbers    []string
	Version           int
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// NewSlot constructs a pending berthing slot.
func NewSlot(id, voyageID, portCode string, start, end time.Time, maxLines int) *Slot {
	now := time.Now()
	return &Slot{
		ID:                id,
		VoyageID:          voyageID,
		PortCode:          portCode,
		Start:             start,
		End:               end,
		MaxOperationLines: maxLines,
		Status:            SlotPending,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
}

// ConfirmEscort marks the ice escort as confirmed for this slot, making it
// eligible for locking under rule three.
func (s *Slot) ConfirmEscort() {
	s.EscortConfirmed = true
	s.UpdatedAt = time.Now()
}

// Lock finalises the berthing slot. Rule three requires the ice escort window
// to be confirmed before locking.
func (s *Slot) Lock(escortConfirmed bool) error {
	if s.Status == SlotReleased {
		return ErrSlotReleased
	}
	if s.Status == SlotLocked {
		return ErrSlotAlreadyLocked
	}
	if !escortConfirmed {
		return ErrEscortNotConfirmed
	}
	s.Status = SlotLocked
	s.Version++
	s.UpdatedAt = time.Now()
	return nil
}

// AddOperationLine assigns one operation line to the slot, subject to the
// terminal operation-line quota (rule four).
func (s *Slot) AddOperationLine(bookingNumber string) error {
	if s.Status != SlotLocked {
		return ErrSlotNotLocked
	}
	if s.OperationLines >= s.MaxOperationLines {
		return ErrQuotaExceeded
	}
	s.OperationLines++
	s.BookingNumbers = append(s.BookingNumbers, bookingNumber)
	s.Version++
	s.UpdatedAt = time.Now()
	return nil
}

// Release rolls back a locked slot. Used when an ice escort disruption
// invalidates the original plan.
func (s *Slot) Release() error {
	if s.Status != SlotLocked {
		return ErrSlotNotLocked
	}
	s.Status = SlotReleased
	s.Version++
	s.UpdatedAt = time.Now()
	return nil
}

// Reopen prepares a released slot for re-arrangement after a disruption.
func (s *Slot) Reopen() {
	s.Status = SlotPending
	s.EscortConfirmed = false
	s.OperationLines = 0
	s.BookingNumbers = nil
	s.Version++
	s.UpdatedAt = time.Now()
}

// Shift moves the slot window by a duration delta during re-arrangement.
func (s *Slot) Shift(delta time.Duration) {
	s.Start = s.Start.Add(delta)
	s.End = s.End.Add(delta)
	s.UpdatedAt = time.Now()
}

// Clone returns a deep copy of the slot.
func (s *Slot) Clone() *Slot {
	cp := *s
	if s.BookingNumbers != nil {
		cp.BookingNumbers = make([]string, len(s.BookingNumbers))
		copy(cp.BookingNumbers, s.BookingNumbers)
	}
	return &cp
}
