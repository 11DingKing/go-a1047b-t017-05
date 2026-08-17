package service

import (
	"context"
	"sync"
	"time"

	"github.com/arcticfreight/dispatch/internal/domain/container"
)

// MonitoringService handles temperature-controlled container batch creation
// and reading ingestion. It serialises batch mutations so that synchronous
// HTTP ingestion and the background monitor cannot corrupt shared state.
type MonitoringService struct {
	store Store
	mu    sync.Mutex
}

// NewMonitoringService constructs a MonitoringService.
func NewMonitoringService(store Store) *MonitoringService {
	return &MonitoringService{store: store}
}

// CreateBatch persists a new container batch.
func (s *MonitoringService) CreateBatch(ctx context.Context, b *container.Batch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.SaveBatch(ctx, b)
}

// RecordReading applies a temperature reading to a batch. On threshold breach
// the batch is alarmed and frozen (rule two) and ErrThresholdBreached is
// returned so callers can raise a downstream alert.
func (s *MonitoringService) RecordReading(ctx context.Context, batchID string, temp float64, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	batch, err := s.store.GetBatch(ctx, batchID)
	if err != nil {
		return err
	}
	err = batch.RecordReading(temp, at)
	if saveErr := s.store.SaveBatch(ctx, batch); saveErr != nil {
		return saveErr
	}
	return err
}

// GetBatch retrieves a container batch.
func (s *MonitoringService) GetBatch(ctx context.Context, batchID string) (*container.Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.GetBatch(ctx, batchID)
}
