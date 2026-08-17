package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/arcticfreight/dispatch/internal/application/service"
	"github.com/arcticfreight/dispatch/internal/infrastructure/store"
)

func newTestHandler() *Handler {
	st := store.NewMemoryStore()
	notifier := service.NewLoggingNotifier()
	return NewHandler(
		service.NewAllocationService(st),
		service.NewMonitoringService(st),
		service.NewBerthingService(st),
		service.NewEscortService(st, notifier),
		service.NewRescheduleService(st),
	)
}

func doRequest(t *testing.T, h *Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.Routes().ServeHTTP(rr, req)
	return rr
}

func TestHTTPCreateBookingAndAllocate(t *testing.T) {
	h := newTestHandler()
	ctx := context.Background()
	_ = ctx

	deadline := time.Now().Add(48 * time.Hour).Format(time.RFC3339)
	rr := doRequest(t, h, http.MethodPost, "/api/bookings", map[string]any{
		"number":            "HB-1",
		"shipper_id":        "S1",
		"cargo_type":        "battery",
		"sensitivity":       3,
		"volume":            4,
		"delivery_deadline": deadline,
		"voyage_id":         "VH1",
		"port_code":         "P1",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}

	// GET the booking back.
	rr2 := doRequest(t, h, http.MethodGet, "/api/bookings/HB-1", nil)
	if rr2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr2.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rr2.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got["status"] != "draft" {
		t.Fatalf("expected draft, got %v", got["status"])
	}

	// Allocate capacity.
	rr3 := doRequest(t, h, http.MethodPost, "/api/voyages/VH1/allocate", map[string]any{
		"capacity": 10,
	})
	if rr3.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr3.Code, rr3.Body.String())
	}
	var alloc map[string]any
	if err := json.Unmarshal(rr3.Body.Bytes(), &alloc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	results, ok := alloc["results"].([]any)
	if !ok || len(results) != 1 {
		t.Fatalf("expected 1 result, got %v", alloc)
	}
	first := results[0].(map[string]any)
	if first["allocated"] != true {
		t.Fatal("booking should be allocated")
	}

	// Load the booking (no container batch → should succeed).
	rr4 := doRequest(t, h, http.MethodPost, "/api/bookings/HB-1/load", nil)
	if rr4.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr4.Code, rr4.Body.String())
	}
}

func TestHTTPConfirmEscortAndLockBerth(t *testing.T) {
	h := newTestHandler()

	start := time.Now().Format(time.RFC3339)
	end := time.Now().Add(time.Hour).Format(time.RFC3339)

	// Create escort window.
	rr := doRequest(t, h, http.MethodPost, "/api/escorts", map[string]any{
		"id": "HE1", "voyage_id": "VH2", "start": start, "end": end,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create escort: expected 201, got %d: %s", rr.Code, rr.Body.String())
	}

	// Create berth slot on same voyage.
	bs := time.Now().Add(48 * time.Hour).Format(time.RFC3339)
	be := time.Now().Add(50 * time.Hour).Format(time.RFC3339)
	rr2 := doRequest(t, h, http.MethodPost, "/api/berths", map[string]any{
		"id": "HB1", "voyage_id": "VH2", "port_code": "P2",
		"start": bs, "end": be, "max_operation_lines": 2,
	})
	if rr2.Code != http.StatusCreated {
		t.Fatalf("create berth: expected 201, got %d", rr2.Code)
	}

	// Try to lock before escort confirmed → 409.
	rr3 := doRequest(t, h, http.MethodPost, "/api/berths/HB1/lock", map[string]any{
		"booking_number": "B-Z",
	})
	if rr3.Code != http.StatusConflict {
		t.Fatalf("expected 409 before escort confirmed, got %d", rr3.Code)
	}

	// Confirm escort.
	rr4 := doRequest(t, h, http.MethodPost, "/api/escorts/HE1/confirm", nil)
	if rr4.Code != http.StatusOK {
		t.Fatalf("confirm escort: expected 200, got %d", rr4.Code)
	}

	// Now lock the berth.
	rr5 := doRequest(t, h, http.MethodPost, "/api/berths/HB1/lock", map[string]any{
		"booking_number": "B-Z",
	})
	if rr5.Code != http.StatusOK {
		t.Fatalf("lock berth: expected 200, got %d: %s", rr5.Code, rr5.Body.String())
	}
}

func TestHTTPRecordTemperatureAndFreeze(t *testing.T) {
	h := newTestHandler()

	// Create a container batch with threshold 0..10.
	rr := doRequest(t, h, http.MethodPost, "/api/containers", map[string]any{
		"id": "HC1", "booking_id": "B-T", "voyage_id": "VH3",
		"cargo_type": "battery", "target_temp": 5,
		"min_threshold": 0, "max_threshold": 10,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create container: expected 201, got %d: %s", rr.Code, rr.Body.String())
	}

	// Normal reading.
	rr2 := doRequest(t, h, http.MethodPost, "/api/containers/HC1/readings", map[string]any{
		"temperature": 5,
	})
	if rr2.Code != http.StatusOK {
		t.Fatalf("normal reading: expected 200, got %d", rr2.Code)
	}
	var resp map[string]any
	json.Unmarshal(rr2.Body.Bytes(), &resp)
	if resp["alarmed"] != false {
		t.Fatal("normal reading should not alarm")
	}

	// Breaching reading.
	rr3 := doRequest(t, h, http.MethodPost, "/api/containers/HC1/readings", map[string]any{
		"temperature": 99,
	})
	if rr3.Code != http.StatusOK {
		t.Fatalf("breach reading: expected 200, got %d: %s", rr3.Code, rr3.Body.String())
	}
	json.Unmarshal(rr3.Body.Bytes(), &resp)
	if resp["alarmed"] != true {
		t.Fatal("breach reading should alarm")
	}
	if resp["status"] != "frozen" {
		t.Fatalf("expected frozen, got %v", resp["status"])
	}

	// Subsequent reading on frozen batch → 409.
	rr4 := doRequest(t, h, http.MethodPost, "/api/containers/HC1/readings", map[string]any{
		"temperature": 5,
	})
	if rr4.Code != http.StatusConflict {
		t.Fatalf("expected 409 on frozen batch, got %d", rr4.Code)
	}
}

func TestHTTPRescheduleEndpoint(t *testing.T) {
	h := newTestHandler()
	deadline := time.Now().Add(48 * time.Hour).Format(time.RFC3339)

	// Create and allocate a booking first.
	_ = doRequest(t, h, http.MethodPost, "/api/bookings", map[string]any{
		"number": "HR-1", "shipper_id": "S1", "cargo_type": "battery",
		"sensitivity": 2, "volume": 2, "delivery_deadline": deadline,
		"voyage_id": "VH4", "port_code": "PORT-OLD",
	})
	_ = doRequest(t, h, http.MethodPost, "/api/voyages/VH4/allocate", map[string]any{
		"capacity": 10,
	})

	// Reschedule to a new port and deadline.
	newDeadline := time.Now().Add(120 * time.Hour).Format(time.RFC3339)
	rr := doRequest(t, h, http.MethodPost, "/api/bookings/HR-1/reschedule", map[string]any{
		"new_port_code": "PORT-NEW", "new_deadline": newDeadline,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("reschedule: expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]any
	json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp["number"] != "HR-1" {
		t.Fatalf("booking number changed: %v", resp["number"])
	}
	if resp["port_code"] != "PORT-NEW" {
		t.Fatalf("port not updated: %v", resp["port_code"])
	}
	if resp["status"] != "rescheduled" {
		t.Fatalf("expected rescheduled, got %v", resp["status"])
	}

	// Booking not found → 404.
	rr2 := doRequest(t, h, http.MethodPost, "/api/bookings/NOPE/reschedule", map[string]any{
		"new_port_code": "X",
	})
	if rr2.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing booking, got %d", rr2.Code)
	}
}
