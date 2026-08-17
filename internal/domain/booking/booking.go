// Package booking defines the booking aggregate for Arctic-route freight
// dispatch during peak season. A booking captures a shipper's request for
// temperature-sensitive cargo capacity and drives the allocation, loading and
// delivery lifecycle.
package booking

import (
	"errors"
	"time"
)

// CargoType identifies the kind of cargo carried by a booking.
type CargoType string

const (
	// CargoTypeEnergyStorage represents energy-storage cabinets (储能柜).
	CargoTypeEnergyStorage CargoType = "energy_storage"
	// CargoTypeBattery represents battery cabinets (电池柜).
	CargoTypeBattery CargoType = "battery"
	// CargoTypeTempControlled represents general temperature-controlled containers.
	CargoTypeTempControlled CargoType = "temp_controlled"
)

// SensitivityLevel ranks temperature sensitivity; a higher value means the
// cargo is more sensitive to temperature deviation and therefore receives
// higher scheduling priority under rule one.
type SensitivityLevel int

const (
	SensitivityLow      SensitivityLevel = 0
	SensitivityMedium   SensitivityLevel = 1
	SensitivityHigh     SensitivityLevel = 2
	SensitivityCritical SensitivityLevel = 3
)

// Status is the lifecycle state of a booking.
type Status string

const (
	StatusDraft        Status = "draft"
	StatusQuotaChecked Status = "quota_checked"
	StatusAllocated    Status = "allocated"
	StatusLoaded       Status = "loaded"
	StatusInTransit    Status = "in_transit"
	StatusDelivered    Status = "delivered"
	StatusRescheduled  Status = "rescheduled"
	StatusCancelled    Status = "cancelled"
)

// Errors returned by booking operations.
var (
	ErrInvalidTransition = errors.New("invalid booking state transition")
	ErrZeroVolume        = errors.New("booking volume must be positive")
	ErrMissingDeadline   = errors.New("booking delivery deadline is required")
	ErrMissingShipper    = errors.New("booking shipper id is required")
)

// allowedTransitions encodes the booking state machine. A rescheduled booking
// re-enters the pipeline (declaration + allocation) while keeping its number.
var allowedTransitions = map[Status][]Status{
	StatusDraft:        {StatusQuotaChecked, StatusCancelled},
	StatusQuotaChecked: {StatusAllocated, StatusCancelled},
	StatusAllocated:    {StatusLoaded, StatusRescheduled, StatusCancelled},
	StatusLoaded:       {StatusInTransit, StatusRescheduled},
	StatusInTransit:    {StatusDelivered, StatusRescheduled},
	StatusDelivered:    {},
	StatusRescheduled:  {StatusQuotaChecked, StatusAllocated, StatusCancelled},
	StatusCancelled:    {},
}

// CanTransition reports whether moving from one status to another is permitted.
func CanTransition(from, to Status) bool {
	for _, s := range allowedTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Booking is the core booking aggregate root.
type Booking struct {
	Number           string
	ShipperID        string
	CargoType        CargoType
	Sensitivity      SensitivityLevel
	Volume           int
	DeliveryDeadline time.Time
	VoyageID         string
	ContainerBatchID string
	BerthID          string
	PortCode         string
	Status           Status
	CreatedAt        time.Time
	UpdatedAt        time.Time
	Version          int
}

// NewBooking constructs a booking in the draft state.
func NewBooking(number, shipperID string, ct CargoType, sens SensitivityLevel, vol int, deadline time.Time, voyageID, portCode string) *Booking {
	now := time.Now()
	return &Booking{
		Number:           number,
		ShipperID:        shipperID,
		CargoType:        ct,
		Sensitivity:      sens,
		Volume:           vol,
		DeliveryDeadline: deadline,
		VoyageID:         voyageID,
		PortCode:         portCode,
		Status:           StatusDraft,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
}

// Validate checks booking invariants before persistence.
func (b *Booking) Validate() error {
	if b.ShipperID == "" {
		return ErrMissingShipper
	}
	if b.Volume <= 0 {
		return ErrZeroVolume
	}
	if b.DeliveryDeadline.IsZero() {
		return ErrMissingDeadline
	}
	return nil
}

// Transition moves the booking to a new state if the transition is allowed.
func (b *Booking) Transition(to Status) error {
	if !CanTransition(b.Status, to) {
		return ErrInvalidTransition
	}
	b.Status = to
	b.UpdatedAt = time.Now()
	b.Version++
	return nil
}

// PriorityLess implements rule one: peak-season capacity is allocated by
// back-calculating from the delivery deadline (earlier deadline wins) and, on
// a tie, by temperature sensitivity (higher sensitivity wins). It returns true
// when a should be served before b.
func PriorityLess(a, b *Booking) bool {
	if !a.DeliveryDeadline.Equal(b.DeliveryDeadline) {
		return a.DeliveryDeadline.Before(b.DeliveryDeadline)
	}
	if a.Sensitivity != b.Sensitivity {
		return a.Sensitivity > b.Sensitivity
	}
	// Stable tie-breaker on creation order keeps the sort deterministic.
	return a.CreatedAt.Before(b.CreatedAt)
}

// Clone returns a deep copy of the booking.
func (b *Booking) Clone() *Booking {
	cp := *b
	return &cp
}
