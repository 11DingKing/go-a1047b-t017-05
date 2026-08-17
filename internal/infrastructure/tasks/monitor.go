// Package tasks implements background workers that support the in-transit
// guarantee. The Monitor ingests asynchronous sensor readings from a queue and
// applies them through the MonitoringService, collecting alarms when
// thresholds are breached.
package tasks

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/arcticfreight/dispatch/internal/application/service"
	"github.com/arcticfreight/dispatch/internal/domain/container"
)

// RawReading is a queued sensor observation awaiting processing.
type RawReading struct {
	BatchID     string
	Temperature float64
	RecordedAt  time.Time
}

// Alarm records a threshold breach detected by the monitor.
type Alarm struct {
	BatchID     string
	BookingID   string
	Temperature float64
	Reason      string
	At          time.Time
}

// Monitor ingests queued temperature readings and raises alarms on threshold
// breach. It is the in-transit guarantee background worker.
type Monitor struct {
	svc    *service.MonitoringService
	mu     sync.Mutex
	queue  []RawReading
	alarms []Alarm
	stop   chan struct{}
}

// NewMonitor constructs a Monitor backed by the given MonitoringService.
func NewMonitor(svc *service.MonitoringService) *Monitor {
	return &Monitor{
		svc:  svc,
		stop: make(chan struct{}),
	}
}

// Submit enqueues a raw reading for asynchronous processing.
func (m *Monitor) Submit(r RawReading) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queue = append(m.queue, r)
}

// Process drains the queue, applying readings and collecting alarms. It
// returns the alarms raised during this drain. Process is safe to call
// concurrently with Submit and Start.
func (m *Monitor) Process(ctx context.Context) []Alarm {
	m.mu.Lock()
	readings := m.queue
	m.queue = nil
	m.mu.Unlock()

	raised := make([]Alarm, 0)
	for _, r := range readings {
		err := m.svc.RecordReading(ctx, r.BatchID, r.Temperature, r.RecordedAt)
		if errors.Is(err, container.ErrThresholdBreached) {
			batch, gerr := m.svc.GetBatch(ctx, r.BatchID)
			alarm := Alarm{
				BatchID:     r.BatchID,
				Temperature: r.Temperature,
				Reason:      "temperature threshold breached",
				At:          r.RecordedAt,
			}
			if gerr == nil && batch != nil {
				alarm.BookingID = batch.BookingID
				if batch.AlarmReason != "" {
					alarm.Reason = batch.AlarmReason
				}
			}
			raised = append(raised, alarm)
		}
	}

	if len(raised) > 0 {
		m.mu.Lock()
		m.alarms = append(m.alarms, raised...)
		m.mu.Unlock()
	}
	return raised
}

// Alarms returns a copy of all alarms raised since construction.
func (m *Monitor) Alarms() []Alarm {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Alarm, len(m.alarms))
	copy(out, m.alarms)
	return out
}

// Start launches the background ticker loop. It returns immediately; the loop
// runs until Stop is called or the context is cancelled.
func (m *Monitor) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-m.stop:
				return
			case <-ticker.C:
				m.Process(ctx)
			}
		}
	}()
}

// Stop signals the background loop to exit.
func (m *Monitor) Stop() {
	select {
	case <-m.stop:
		// already closed
	default:
		close(m.stop)
	}
}
