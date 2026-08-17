// Package escort models ice-zone escort windows that gate Arctic-route
// berthing plans.
package escort

import (
	"errors"
	"time"
)

// WindowStatus is the state of an ice escort window.
type WindowStatus string

const (
	WindowProposed  WindowStatus = "proposed"
	WindowConfirmed WindowStatus = "confirmed"
	WindowCancelled WindowStatus = "cancelled"
	WindowDelayed   WindowStatus = "delayed"
)

// Errors returned by escort operations.
var (
	ErrWindowAlreadyConfirmed = errors.New("escort window already confirmed")
	ErrWindowNotProposed      = errors.New("escort window is not in proposed state")
	ErrWindowAlreadyDisrupted = errors.New("escort window already disrupted")
	ErrInvalidWindow          = errors.New("invalid escort window time range")
)

// Window represents an ice-zone convoy escort time window for a voyage.
type Window struct {
	ID          string
	VoyageID    string
	Start       time.Time
	End         time.Time
	Status      WindowStatus
	ConfirmedAt *time.Time
	NewStart    *time.Time
	NewEnd      *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// NewWindow constructs a proposed escort window.
func NewWindow(id, voyageID string, start, end time.Time) (*Window, error) {
	if !start.Before(end) {
		return nil, ErrInvalidWindow
	}
	now := time.Now()
	return &Window{
		ID:        id,
		VoyageID:  voyageID,
		Start:     start,
		End:       end,
		Status:    WindowProposed,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// Confirm locks in the escort window, enabling berthing-slot locking.
func (w *Window) Confirm() error {
	if w.Status == WindowConfirmed {
		return ErrWindowAlreadyConfirmed
	}
	if w.Status != WindowProposed {
		return ErrWindowNotProposed
	}
	now := time.Now()
	w.Status = WindowConfirmed
	w.ConfirmedAt = &now
	w.UpdatedAt = now
	return nil
}

// Disrupt marks the window as cancelled or delayed. A disruption triggers the
// rollback and re-arrangement flow in the application layer.
func (w *Window) Disrupt(delayed bool, newStart, newEnd *time.Time) error {
	if w.Status == WindowCancelled || w.Status == WindowDelayed {
		return ErrWindowAlreadyDisrupted
	}
	now := time.Now()
	if delayed {
		w.Status = WindowDelayed
		w.NewStart = newStart
		w.NewEnd = newEnd
	} else {
		w.Status = WindowCancelled
	}
	w.UpdatedAt = now
	return nil
}

// IsDisrupted reports whether the window has been cancelled or delayed.
func (w *Window) IsDisrupted() bool {
	return w.Status == WindowCancelled || w.Status == WindowDelayed
}

// DelayDelta returns the duration by which the escort window shifted, or zero
// if the window was not delayed.
func (w *Window) DelayDelta() time.Duration {
	if w.Status != WindowDelayed || w.NewStart == nil {
		return 0
	}
	return w.NewStart.Sub(w.Start)
}

// Clone returns a deep copy of the window.
func (w *Window) Clone() *Window {
	cp := *w
	if w.ConfirmedAt != nil {
		t := *w.ConfirmedAt
		cp.ConfirmedAt = &t
	}
	if w.NewStart != nil {
		t := *w.NewStart
		cp.NewStart = &t
	}
	if w.NewEnd != nil {
		t := *w.NewEnd
		cp.NewEnd = &t
	}
	return &cp
}
