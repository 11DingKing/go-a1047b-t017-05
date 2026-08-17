// Package container models temperature-controlled container batches and the
// monitoring rules that protect cold-chain and hazardous cargo in transit.
package container

import (
	"errors"
	"time"
)

// CargoType identifies the physical cabinet type for monitoring purposes.
type CargoType string

const (
	CargoTypeEnergyStorage CargoType = "energy_storage"
	CargoTypeBattery       CargoType = "battery"
)

// MonitoringStatus is the operational state of a container batch.
type MonitoringStatus string

const (
	StatusMonitoring MonitoringStatus = "monitoring"
	StatusAlarmed    MonitoringStatus = "alarmed"
	StatusFrozen     MonitoringStatus = "frozen"
)

// Errors returned by container operations.
var (
	ErrContainerFrozen   = errors.New("container batch is frozen, no further operations allowed")
	ErrThresholdBreached = errors.New("temperature reading breached threshold; container alarmed and frozen")
	ErrInvalidThreshold  = errors.New("invalid threshold configuration: min must be below max")
)

// Reading captures a single temperature observation.
type Reading struct {
	Temperature float64
	RecordedAt  time.Time
	Breached    bool
}

// Batch is a temperature-controlled container batch linked to a booking.
type Batch struct {
	ID            string
	BookingID     string
	VoyageID      string
	Type          CargoType
	TargetTemp    float64
	MinThreshold  float64
	MaxThreshold  float64
	Readings      []Reading
	Status        MonitoringStatus
	AlarmReason   string
	AlarmRaisedAt *time.Time
	FrozenAt      *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// NewBatch constructs a monitoring batch with validated thresholds.
func NewBatch(id, bookingID, voyageID string, ct CargoType, target, min, max float64) (*Batch, error) {
	if min >= max {
		return nil, ErrInvalidThreshold
	}
	now := time.Now()
	return &Batch{
		ID:           id,
		BookingID:    bookingID,
		VoyageID:     voyageID,
		Type:         ct,
		TargetTemp:   target,
		MinThreshold: min,
		MaxThreshold: max,
		Status:       StatusMonitoring,
		CreatedAt:    now,
		UpdatedAt:    now,
	}, nil
}

// IsFrozen reports whether the batch is frozen for subsequent operations
// (rule two).
func (b *Batch) IsFrozen() bool {
	return b.Status == StatusFrozen
}

// RecordReading records a temperature observation. When the reading breaches
// the configured threshold the batch is immediately alarmed and frozen (rule
// two), blocking all further operations on this container.
func (b *Batch) RecordReading(temp float64, at time.Time) error {
	if b.IsFrozen() {
		return ErrContainerFrozen
	}
	breached := temp < b.MinThreshold || temp > b.MaxThreshold
	b.Readings = append(b.Readings, Reading{Temperature: temp, RecordedAt: at, Breached: breached})
	b.UpdatedAt = time.Now()
	if breached {
		b.raiseAlarm()
		b.freeze()
		return ErrThresholdBreached
	}
	return nil
}

func (b *Batch) raiseAlarm() {
	now := time.Now()
	b.Status = StatusAlarmed
	b.AlarmRaisedAt = &now
	b.AlarmReason = "temperature threshold breached"
}

func (b *Batch) freeze() {
	now := time.Now()
	b.Status = StatusFrozen
	b.FrozenAt = &now
}

// LatestReading returns the most recent reading, or nil if none exist.
func (b *Batch) LatestReading() *Reading {
	if len(b.Readings) == 0 {
		return nil
	}
	r := b.Readings[len(b.Readings)-1]
	return &r
}

// Clone returns a deep copy of the batch.
func (b *Batch) Clone() *Batch {
	cp := *b
	if b.Readings != nil {
		cp.Readings = make([]Reading, len(b.Readings))
		copy(cp.Readings, b.Readings)
	}
	if b.AlarmRaisedAt != nil {
		t := *b.AlarmRaisedAt
		cp.AlarmRaisedAt = &t
	}
	if b.FrozenAt != nil {
		t := *b.FrozenAt
		cp.FrozenAt = &t
	}
	return &cp
}
