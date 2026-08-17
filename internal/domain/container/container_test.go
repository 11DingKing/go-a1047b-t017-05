package container

import (
	"errors"
	"testing"
	"time"
)

func TestContainerRecordReadingNormal(t *testing.T) {
	batch, err := NewBatch("BAT1", "B1", "V1", CargoTypeBattery, -18, -25, -10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := batch.RecordReading(-18, time.Now()); err != nil {
		t.Fatalf("normal reading should succeed, got %v", err)
	}
	if batch.Status != StatusMonitoring {
		t.Fatalf("expected monitoring, got %s", batch.Status)
	}
	if batch.LatestReading() == nil {
		t.Fatal("expected a reading to be recorded")
	}
	if batch.LatestReading().Breached {
		t.Fatal("in-range reading should not be breached")
	}
}

func TestContainerThresholdBreachAlarmsAndFreezes(t *testing.T) {
	batch, err := NewBatch("BAT2", "B2", "V1", CargoTypeEnergyStorage, 5, 0, 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Normal reading first.
	if err := batch.RecordReading(5, time.Now()); err != nil {
		t.Fatalf("normal reading failed: %v", err)
	}
	if batch.IsFrozen() {
		t.Fatal("batch should not be frozen after normal reading")
	}

	// Breaching reading: over the max threshold.
	err = batch.RecordReading(15, time.Now())
	if !errors.Is(err, ErrThresholdBreached) {
		t.Fatalf("expected ErrThresholdBreached, got %v", err)
	}
	if !batch.IsFrozen() {
		t.Fatal("batch should be frozen after threshold breach")
	}
	if batch.Status != StatusFrozen {
		t.Fatalf("expected frozen status, got %s", batch.Status)
	}
	if batch.AlarmRaisedAt == nil || batch.FrozenAt == nil {
		t.Fatal("alarm and freeze timestamps should be set")
	}

	// Subsequent operations on a frozen batch are blocked (rule two).
	if err := batch.RecordReading(5, time.Now()); !errors.Is(err, ErrContainerFrozen) {
		t.Fatalf("expected ErrContainerFrozen on frozen batch, got %v", err)
	}
}

func TestContainerInvalidThreshold(t *testing.T) {
	t.Run("min equals max", func(t *testing.T) {
		_, err := NewBatch("BAT3", "B3", "V1", CargoTypeBattery, 5, 10, 10)
		if !errors.Is(err, ErrInvalidThreshold) {
			t.Fatalf("expected ErrInvalidThreshold, got %v", err)
		}
	})
	t.Run("min above max", func(t *testing.T) {
		_, err := NewBatch("BAT4", "B4", "V1", CargoTypeBattery, 5, 15, 10)
		if !errors.Is(err, ErrInvalidThreshold) {
			t.Fatalf("expected ErrInvalidThreshold, got %v", err)
		}
	})
}
