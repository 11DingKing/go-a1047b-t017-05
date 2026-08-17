// Package api exposes the dispatch workflow over HTTP. It wires application
// services to REST endpoints and maps domain errors to HTTP status codes.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/arcticfreight/dispatch/internal/application/service"
	"github.com/arcticfreight/dispatch/internal/domain/berthing"
	"github.com/arcticfreight/dispatch/internal/domain/booking"
	"github.com/arcticfreight/dispatch/internal/domain/container"
	"github.com/arcticfreight/dispatch/internal/domain/escort"
)

// Handler wires application services to HTTP routes.
type Handler struct {
	allocation    *service.AllocationService
	monitoring    *service.MonitoringService
	berthing      *service.BerthingService
	escort        *service.EscortService
	rescheduleSvc *service.RescheduleService
}

// NewHandler constructs a Handler.
func NewHandler(
	allocation *service.AllocationService,
	monitoring *service.MonitoringService,
	berthing *service.BerthingService,
	escort *service.EscortService,
	rescheduleSvc *service.RescheduleService,
) *Handler {
	return &Handler{
		allocation:    allocation,
		monitoring:    monitoring,
		berthing:      berthing,
		escort:        escort,
		rescheduleSvc: rescheduleSvc,
	}
}

// Routes returns the HTTP handler with all routes registered.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("POST /api/bookings", h.createBooking)
	mux.HandleFunc("GET /api/bookings/{id}", h.getBooking)
	mux.HandleFunc("POST /api/bookings/{id}/load", h.loadBooking)
	mux.HandleFunc("POST /api/bookings/{id}/reschedule", h.reschedule)
	mux.HandleFunc("POST /api/voyages/{id}/allocate", h.allocateCapacity)
	mux.HandleFunc("POST /api/containers", h.createContainer)
	mux.HandleFunc("POST /api/containers/{id}/readings", h.recordReading)
	mux.HandleFunc("POST /api/escorts", h.createEscort)
	mux.HandleFunc("POST /api/escorts/{id}/confirm", h.confirmEscort)
	mux.HandleFunc("POST /api/escorts/{id}/disrupt", h.disruptEscort)
	mux.HandleFunc("POST /api/berths", h.createBerth)
	mux.HandleFunc("POST /api/berths/{id}/lock", h.lockBerth)
	return mux
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type createBookingReq struct {
	Number      string `json:"number"`
	ShipperID   string `json:"shipper_id"`
	CargoType   string `json:"cargo_type"`
	Sensitivity int    `json:"sensitivity"`
	Volume      int    `json:"volume"`
	Deadline    string `json:"delivery_deadline"`
	VoyageID    string `json:"voyage_id"`
	PortCode    string `json:"port_code"`
}

type bookingResp struct {
	Number           string `json:"number"`
	ShipperID        string `json:"shipper_id"`
	CargoType        string `json:"cargo_type"`
	Sensitivity      int    `json:"sensitivity"`
	Volume           int    `json:"volume"`
	DeliveryDeadline string `json:"delivery_deadline"`
	VoyageID         string `json:"voyage_id"`
	PortCode         string `json:"port_code"`
	Status           string `json:"status"`
	BerthID          string `json:"berth_id"`
}

type allocateReq struct {
	Capacity int `json:"capacity"`
}

type allocateResp struct {
	Results []service.AllocationResult `json:"results"`
}

type createContainerReq struct {
	ID         string  `json:"id"`
	BookingID  string  `json:"booking_id"`
	VoyageID   string  `json:"voyage_id"`
	CargoType  string  `json:"cargo_type"`
	TargetTemp float64 `json:"target_temp"`
	MinTemp    float64 `json:"min_threshold"`
	MaxTemp    float64 `json:"max_threshold"`
}

type recordReadingReq struct {
	Temperature float64 `json:"temperature"`
}

type readingResp struct {
	BatchID string `json:"batch_id"`
	Status  string `json:"status"`
	Alarmed bool   `json:"alarmed"`
}

type createEscortReq struct {
	ID       string `json:"id"`
	VoyageID string `json:"voyage_id"`
	Start    string `json:"start"`
	End      string `json:"end"`
}

type disruptReq struct {
	Delayed  bool   `json:"delayed"`
	NewStart string `json:"new_start"`
	NewEnd   string `json:"new_end"`
}

type disruptResp struct {
	WindowID         string   `json:"window_id"`
	AffectedBookings []string `json:"affected_bookings"`
	NotifiedShippers []string `json:"notified_shippers"`
}

type createBerthReq struct {
	ID                string `json:"id"`
	VoyageID          string `json:"voyage_id"`
	PortCode          string `json:"port_code"`
	Start             string `json:"start"`
	End               string `json:"end"`
	MaxOperationLines int    `json:"max_operation_lines"`
}

type lockBerthReq struct {
	BookingNumber string `json:"booking_number"`
}

type rescheduleReq struct {
	NewPortCode string `json:"new_port_code"`
	NewDeadline string `json:"new_deadline"`
}

type errorResp struct {
	Error string `json:"error"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) createBooking(w http.ResponseWriter, r *http.Request) {
	var req createBookingReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	deadline, err := parseTime(req.Deadline)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	b := booking.NewBooking(
		req.Number, req.ShipperID, booking.CargoType(req.CargoType),
		booking.SensitivityLevel(req.Sensitivity), req.Volume, deadline,
		req.VoyageID, req.PortCode,
	)
	if err := h.allocation.SubmitRequest(r.Context(), b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, toBookingResp(b))
}

func (h *Handler) getBooking(w http.ResponseWriter, r *http.Request) {
	number := r.PathValue("id")
	b, err := h.allocation.GetBooking(r.Context(), number)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, toBookingResp(b))
}

func (h *Handler) loadBooking(w http.ResponseWriter, r *http.Request) {
	number := r.PathValue("id")
	if err := h.allocation.LoadBooking(r.Context(), number); err != nil {
		writeDomainError(w, err)
		return
	}
	b, err := h.allocation.GetBooking(r.Context(), number)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, toBookingResp(b))
}

func (h *Handler) allocateCapacity(w http.ResponseWriter, r *http.Request) {
	voyageID := r.PathValue("id")
	var req allocateReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	results, err := h.allocation.AllocateCapacity(r.Context(), voyageID, req.Capacity)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, allocateResp{Results: results})
}

func (h *Handler) createContainer(w http.ResponseWriter, r *http.Request) {
	var req createContainerReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	batch, err := container.NewBatch(
		req.ID, req.BookingID, req.VoyageID, container.CargoType(req.CargoType),
		req.TargetTemp, req.MinTemp, req.MaxTemp,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := h.monitoring.CreateBatch(r.Context(), batch); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"id": batch.ID, "status": string(batch.Status),
	})
}

func (h *Handler) recordReading(w http.ResponseWriter, r *http.Request) {
	batchID := r.PathValue("id")
	var req recordReadingReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	err := h.monitoring.RecordReading(r.Context(), batchID, req.Temperature, time.Now())
	if err != nil && !errors.Is(err, container.ErrThresholdBreached) {
		writeDomainError(w, err)
		return
	}
	batch, gerr := h.monitoring.GetBatch(r.Context(), batchID)
	if gerr != nil {
		writeError(w, http.StatusNotFound, gerr)
		return
	}
	writeJSON(w, http.StatusOK, readingResp{
		BatchID: batch.ID,
		Status:  string(batch.Status),
		Alarmed: batch.IsFrozen(),
	})
}

func (h *Handler) createEscort(w http.ResponseWriter, r *http.Request) {
	var req createEscortReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	start, err := parseTime(req.Start)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	end, err := parseTime(req.End)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	wnd, err := escort.NewWindow(req.ID, req.VoyageID, start, end)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := h.escort.CreateWindow(r.Context(), wnd); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"id": wnd.ID, "status": string(wnd.Status),
	})
}

func (h *Handler) confirmEscort(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.escort.ConfirmWindow(r.Context(), id); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": "confirmed"})
}

func (h *Handler) disruptEscort(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req disruptReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var newStart, newEnd *time.Time
	if req.NewStart != "" {
		t, err := parseTime(req.NewStart)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		newStart = &t
	}
	if req.NewEnd != "" {
		t, err := parseTime(req.NewEnd)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		newEnd = &t
	}
	report, err := h.escort.DisruptWindow(r.Context(), id, req.Delayed, newStart, newEnd)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, disruptResp{
		WindowID:         report.WindowID,
		AffectedBookings: report.AffectedBookings,
		NotifiedShippers: report.NotifiedShippers,
	})
}

func (h *Handler) createBerth(w http.ResponseWriter, r *http.Request) {
	var req createBerthReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	start, err := parseTime(req.Start)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	end, err := parseTime(req.End)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	slot := berthing.NewSlot(req.ID, req.VoyageID, req.PortCode, start, end, req.MaxOperationLines)
	if err := h.berthing.CreateSlot(r.Context(), slot); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"id": slot.ID, "status": string(slot.Status),
	})
}

func (h *Handler) lockBerth(w http.ResponseWriter, r *http.Request) {
	slotID := r.PathValue("id")
	var req lockBerthReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := h.berthing.LockSlot(r.Context(), slotID, req.BookingNumber); err != nil {
		writeDomainError(w, err)
		return
	}
	slot, err := h.berthing.GetSlot(r.Context(), slotID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":              slot.ID,
		"status":          string(slot.Status),
		"operation_lines": slot.OperationLines,
	})
}

func (h *Handler) reschedule(w http.ResponseWriter, r *http.Request) {
	number := r.PathValue("id")
	var req rescheduleReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	svcReq := service.RescheduleRequest{BookingNumber: number, NewPortCode: req.NewPortCode}
	if req.NewDeadline != "" {
		t, err := parseTime(req.NewDeadline)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		svcReq.NewDeadline = &t
	}
	b, err := h.rescheduleSvc.Reschedule(r.Context(), svcReq)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toBookingResp(b))
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	defer r.Body.Close()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, errorResp{Error: err.Error()})
}

func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrBookingNotFound), errors.Is(err, service.ErrSlotNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, booking.ErrInvalidTransition),
		errors.Is(err, berthing.ErrEscortNotConfirmed),
		errors.Is(err, berthing.ErrQuotaExceeded),
		errors.Is(err, berthing.ErrSlotAlreadyLocked),
		errors.Is(err, berthing.ErrSlotNotLocked),
		errors.Is(err, berthing.ErrSlotReleased),
		errors.Is(err, container.ErrContainerFrozen),
		errors.Is(err, container.ErrInvalidThreshold),
		errors.Is(err, escort.ErrWindowAlreadyConfirmed),
		errors.Is(err, escort.ErrWindowNotProposed),
		errors.Is(err, escort.ErrWindowAlreadyDisrupted),
		errors.Is(err, escort.ErrInvalidWindow),
		errors.Is(err, service.ErrQuotaInsufficient):
		writeError(w, http.StatusConflict, err)
	default:
		writeError(w, http.StatusInternalServerError, err)
	}
}

func parseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, s)
}

func toBookingResp(b *booking.Booking) bookingResp {
	return bookingResp{
		Number:           b.Number,
		ShipperID:        b.ShipperID,
		CargoType:        string(b.CargoType),
		Sensitivity:      int(b.Sensitivity),
		Volume:           b.Volume,
		DeliveryDeadline: b.DeliveryDeadline.Format(time.RFC3339),
		VoyageID:         b.VoyageID,
		PortCode:         b.PortCode,
		Status:           string(b.Status),
		BerthID:          b.BerthID,
	}
}

// ServerCtx returns a context suitable for wiring into the HTTP server; it is
// exposed so main and tests share consistent cancellation semantics.
func ServerCtx() (context.Context, context.CancelFunc) {
	return context.WithCancel(context.Background())
}
