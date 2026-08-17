package tasks

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/arcticfreight/dispatch/internal/application/service"
	"github.com/arcticfreight/dispatch/internal/domain/container"
	"github.com/arcticfreight/dispatch/internal/infrastructure/store"
)

func newMonitorEnv(t *testing.T) (*Monitor, *service.MonitoringService, service.Store) {
	t.Helper()
	st := store.NewMemoryStore()
	svc := service.NewMonitoringService(st)
	return NewMonitor(svc), svc, st
}

func TestMonitorProcessesReadingsAndRaisesAlarm(t *testing.T) {
	mon, svc, _ := newMonitorEnv(t)
	ctx := context.Background()

	batch, err := container.NewBatch("M1", "B-MON1", "V1", container.CargoTypeBattery, -18, -25, -10)
	if err != nil {
		t.Fatalf("new batch: %v", err)
	}
	if err := svc.CreateBatch(ctx, batch); err != nil {
		t.Fatalf("create batch: %v", err)
	}

	// Queue a normal reading and a breaching reading.
	mon.Submit(RawReading{BatchID: "M1", Temperature: -18, RecordedAt: time.Now()})
	mon.Submit(RawReading{BatchID: "M1", Temperature: -30, RecordedAt: time.Now()})

	alarms := mon.Process(ctx)
	if len(alarms) != 1 {
		t.Fatalf("expected 1 alarm, got %d", len(alarms))
	}
	if alarms[0].BookingID != "B-MON1" {
		t.Fatalf("expected booking B-MON1, got %s", alarms[0].BookingID)
	}

	// The batch should now be frozen.
	b, _ := svc.GetBatch(ctx, "M1")
	if !b.IsFrozen() {
		t.Fatal("batch should be frozen after breach")
	}

	// Alarms are retained for inspection.
	if len(mon.Alarms()) != 1 {
		t.Fatalf("expected 1 retained alarm, got %d", len(mon.Alarms()))
	}
}

func TestMonitorNormalReadingNoAlarm(t *testing.T) {
	mon, svc, _ := newMonitorEnv(t)
	ctx := context.Background()

	batch, _ := container.NewBatch("M2", "B-MON2", "V1", container.CargoTypeBattery, 5, 0, 10)
	if err := svc.CreateBatch(ctx, batch); err != nil {
		t.Fatalf("create batch: %v", err)
	}

	mon.Submit(RawReading{BatchID: "M2", Temperature: 5, RecordedAt: time.Now()})
	mon.Submit(RawReading{BatchID: "M2", Temperature: 7, RecordedAt: time.Now()})

	alarms := mon.Process(ctx)
	if len(alarms) != 0 {
		t.Fatalf("expected 0 alarms for normal readings, got %d", len(alarms))
	}

	b, _ := svc.GetBatch(ctx, "M2")
	if b.IsFrozen() {
		t.Fatal("batch should not be frozen for normal readings")
	}
	if b.LatestReading() == nil || b.LatestReading().Temperature != 7 {
		t.Fatal("latest reading should be the last submitted value")
	}
}

func TestMonitorSkipsAlreadyFrozenBatch(t *testing.T) {
	mon, svc, _ := newMonitorEnv(t)
	ctx := context.Background()

	batch, _ := container.NewBatch("M3", "B-MON3", "V1", container.CargoTypeBattery, 5, 0, 10)
	_ = svc.CreateBatch(ctx, batch)

	// First breach freezes the batch.
	mon.Submit(RawReading{BatchID: "M3", Temperature: 99, RecordedAt: time.Now()})
	mon.Process(ctx)

	// A second reading on the frozen batch should not raise a new alarm.
	mon.Submit(RawReading{BatchID: "M3", Temperature: 100, RecordedAt: time.Now()})
	alarms := mon.Process(ctx)
	if len(alarms) != 0 {
		t.Fatalf("expected 0 new alarms on frozen batch, got %d", len(alarms))
	}

	// Verify the batch is still frozen and the error was ErrContainerFrozen.
	err := svc.RecordReading(ctx, "M3", 50, time.Now())
	if !errors.Is(err, container.ErrContainerFrozen) {
		t.Fatalf("expected ErrContainerFrozen, got %v", err)
	}
}
