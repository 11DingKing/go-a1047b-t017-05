package booking

import (
	"testing"
	"time"
)

func TestBookingStateMachineTransitions(t *testing.T) {
	t.Run("valid forward path", func(t *testing.T) {
		b := NewBooking("B1", "S1", CargoTypeBattery, SensitivityHigh, 5,
			time.Now().Add(48*time.Hour), "V1", "ARCTIC-1")
		assertTransition(t, b, StatusQuotaChecked)
		assertTransition(t, b, StatusAllocated)
		assertTransition(t, b, StatusLoaded)
		assertTransition(t, b, StatusInTransit)
		assertTransition(t, b, StatusDelivered)
	})

	t.Run("reschedule re-enters pipeline", func(t *testing.T) {
		b := NewBooking("B2", "S1", CargoTypeEnergyStorage, SensitivityCritical, 3,
			time.Now().Add(24*time.Hour), "V1", "ARCTIC-2")
		_ = b.Transition(StatusQuotaChecked)
		_ = b.Transition(StatusAllocated)
		assertTransition(t, b, StatusRescheduled)
		// After reschedule the booking re-enters allocation.
		assertTransition(t, b, StatusAllocated)
	})

	t.Run("invalid transition rejected", func(t *testing.T) {
		b := NewBooking("B3", "S1", CargoTypeTempControlled, SensitivityLow, 2,
			time.Now().Add(72*time.Hour), "V1", "ARCTIC-3")
		if err := b.Transition(StatusLoaded); err != ErrInvalidTransition {
			t.Fatalf("expected ErrInvalidTransition, got %v", err)
		}
	})

	t.Run("delivered is terminal", func(t *testing.T) {
		b := NewBooking("B4", "S1", CargoTypeBattery, SensitivityMedium, 1,
			time.Now().Add(48*time.Hour), "V1", "ARCTIC-4")
		_ = b.Transition(StatusQuotaChecked)
		_ = b.Transition(StatusAllocated)
		_ = b.Transition(StatusLoaded)
		_ = b.Transition(StatusInTransit)
		_ = b.Transition(StatusDelivered)
		if err := b.Transition(StatusRescheduled); err != ErrInvalidTransition {
			t.Fatalf("delivered should be terminal, got %v", err)
		}
	})
}

func assertTransition(t *testing.T, b *Booking, to Status) {
	t.Helper()
	if err := b.Transition(to); err != nil {
		t.Fatalf("expected transition to %s, got %v", to, err)
	}
	if b.Status != to {
		t.Fatalf("expected status %s, got %s", to, b.Status)
	}
}

func TestBookingPriorityOrdering(t *testing.T) {
	base := time.Now()
	earlier := base.Add(24 * time.Hour)
	later := base.Add(72 * time.Hour)

	critical := NewBooking("C", "S", CargoTypeBattery, SensitivityCritical, 1, earlier, "V", "P")
	high := NewBooking("H", "S", CargoTypeBattery, SensitivityHigh, 1, earlier, "V", "P")
	lowEarly := NewBooking("LE", "S", CargoTypeBattery, SensitivityLow, 1, earlier, "V", "P")
	lowLate := NewBooking("LL", "S", CargoTypeBattery, SensitivityLow, 1, later, "V", "P")

	// Earlier deadline always wins regardless of sensitivity.
	if !PriorityLess(lowEarly, lowLate) {
		t.Fatal("earlier deadline should outrank later deadline")
	}
	// Same deadline: higher sensitivity wins.
	if !PriorityLess(critical, high) {
		t.Fatal("critical sensitivity should outrank high at same deadline")
	}
	if !PriorityLess(high, lowEarly) {
		t.Fatal("high sensitivity should outrank low at same deadline")
	}
	// Low-sensitivity early deadline still beats high-sensitivity late deadline.
	highLate := NewBooking("HL", "S", CargoTypeBattery, SensitivityHigh, 1, later, "V", "P")
	if !PriorityLess(lowEarly, highLate) {
		t.Fatal("earlier deadline should outrank higher sensitivity at later deadline")
	}
	// Sanity: later deadline does not beat earlier.
	if PriorityLess(lowLate, lowEarly) {
		t.Fatal("later deadline should not outrank earlier deadline")
	}
}

func TestBookingValidation(t *testing.T) {
	t.Run("zero volume rejected", func(t *testing.T) {
		b := NewBooking("B", "S", CargoTypeBattery, SensitivityLow, 0,
			time.Now().Add(24*time.Hour), "V", "P")
		if err := b.Validate(); err != ErrZeroVolume {
			t.Fatalf("expected ErrZeroVolume, got %v", err)
		}
	})

	t.Run("missing deadline rejected", func(t *testing.T) {
		b := &Booking{
			Number: "B", ShipperID: "S", CargoType: CargoTypeBattery,
			Sensitivity: SensitivityLow, Volume: 1, Status: StatusDraft,
		}
		if err := b.Validate(); err != ErrMissingDeadline {
			t.Fatalf("expected ErrMissingDeadline, got %v", err)
		}
	})

	t.Run("missing shipper rejected", func(t *testing.T) {
		b := &Booking{
			Number: "B", CargoType: CargoTypeBattery, Sensitivity: SensitivityLow,
			Volume: 1, DeliveryDeadline: time.Now().Add(24 * time.Hour), Status: StatusDraft,
		}
		if err := b.Validate(); err != ErrMissingShipper {
			t.Fatalf("expected ErrMissingShipper, got %v", err)
		}
	})

	t.Run("valid booking passes", func(t *testing.T) {
		b := NewBooking("B", "S", CargoTypeBattery, SensitivityLow, 1,
			time.Now().Add(24*time.Hour), "V", "P")
		if err := b.Validate(); err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
	})
}
