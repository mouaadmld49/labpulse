package alerts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/server/devices"
	"labpulse/internal/server/platform"
)

// Guard protects the routes. Built from the auth module.
type Guard struct {
	View, Handle, Manage func(http.Handler) http.Handler
	Viewer               func(context.Context) devices.Viewer
	Name                 func(context.Context) string
	// PurchaseYear reads the age of a computer that the person may see.
	PurchaseYear func(ctx context.Context, device uuid.UUID) (*int, error)
	// Repairs counts the recent breakdowns of a computer.
	Repairs func(ctx context.Context, device uuid.UUID) (int, error)
}

// HTTP exposes the module.
type HTTP struct {
	svc   *Service
	guard Guard
}

// NewHTTP builds the handlers.
func NewHTTP(svc *Service, guard Guard) *HTTP { return &HTTP{svc, guard} }

// Routes registers the routes under /api/v1.
func (h *HTTP) Routes(r chi.Router) {
	r.With(h.guard.View).Get("/alerts", h.open)
	r.With(h.guard.View).Get("/alerts/past", h.past)
	r.With(h.guard.View).Get("/devices/{id}/health", h.health)
	r.With(h.guard.Handle).Post("/alerts/{id}/acknowledge", h.acknowledge(false))
	r.With(h.guard.Handle).Post("/incidents/{id}/acknowledge", h.acknowledge(true))
	r.With(h.guard.Manage).Get("/rooms/{id}/alert-rules", h.settings)
	r.With(h.guard.Manage).Put("/rooms/{id}/alert-rules", h.setSettings)
}

type alertJSON struct {
	ID             uuid.UUID  `json:"id"`
	DeviceID       uuid.UUID  `json:"deviceId"`
	Label          string     `json:"label"`
	RoomID         *uuid.UUID `json:"roomId"`
	Rule           Rule       `json:"rule"`
	Severity       Severity   `json:"severity"`
	Details        Details    `json:"details"`
	OpenedAt       time.Time  `json:"openedAt"`
	ResolvedAt     *time.Time `json:"resolvedAt"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt"`
	AcknowledgedBy string     `json:"acknowledgedBy"`
}

type incidentJSON struct {
	ID             uuid.UUID  `json:"id"`
	RoomID         uuid.UUID  `json:"roomId"`
	Devices        int        `json:"devices"`
	OpenedAt       time.Time  `json:"openedAt"`
	ResolvedAt     *time.Time `json:"resolvedAt"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt"`
	AcknowledgedBy string     `json:"acknowledgedBy"`
}

type listJSON struct {
	Incidents  []incidentJSON `json:"incidents"`
	Alerts     []alertJSON    `json:"alerts"`
	NextCursor *string        `json:"nextCursor"`
}

func alertsJSON(list []Alert) []alertJSON {
	out := make([]alertJSON, len(list))
	for i, a := range list {
		out[i] = alertJSON{a.ID, a.Device, a.Label, a.Room, a.Rule, a.Severity, a.Details, a.OpenedAt, a.ResolvedAt, a.AcknowledgedAt, a.AcknowledgedBy}
	}
	return out
}

func toListJSON(l List) listJSON {
	out := listJSON{Incidents: make([]incidentJSON, len(l.Incidents)), Alerts: alertsJSON(l.Alerts)}
	for i, n := range l.Incidents {
		out.Incidents[i] = incidentJSON{n.ID, n.Room, n.Devices, n.OpenedAt, n.ResolvedAt, n.AcknowledgedAt, n.AcknowledgedBy}
	}
	return out
}

func (h *HTTP) open(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Open(r.Context(), h.guard.Viewer(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, toListJSON(list))
}

const pageSize = 50

func (h *HTTP) past(w http.ResponseWriter, r *http.Request) {
	var after *Cursor
	if text := r.URL.Query().Get("cursor"); text != "" {
		raw, err := base64.RawURLEncoding.DecodeString(text)
		if err != nil || json.Unmarshal(raw, &after) != nil {
			platform.WriteProblem(w, http.StatusBadRequest, "invalid_cursor", "")
			return
		}
	}
	list, err := h.svc.Past(r.Context(), h.guard.Viewer(r.Context()), after, pageSize+1)
	if err != nil {
		fail(w, r, err)
		return
	}
	more := len(list.Alerts) > pageSize
	if more {
		list.Alerts = list.Alerts[:pageSize]
	}
	out := toListJSON(list)
	if more {
		last := list.Alerts[pageSize-1]
		raw, err := json.Marshal(Cursor{last.OpenedAt, last.ID})
		if err != nil {
			fail(w, r, err)
			return
		}
		next := base64.RawURLEncoding.EncodeToString(raw)
		out.NextCursor = &next
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

func (h *HTTP) health(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		fail(w, r, ErrNotFound)
		return
	}
	year, err := h.guard.PurchaseYear(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	repairs, err := h.guard.Repairs(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	health, err := h.svc.Health(r.Context(), id, year, repairs)
	if err != nil {
		fail(w, r, err)
		return
	}
	type reasonJSON struct {
		Reason Rule `json:"reason"`
		Points int  `json:"points"`
	}
	reasons := make([]reasonJSON, len(health.Reasons))
	for i, x := range health.Reasons {
		reasons[i] = reasonJSON{x.Rule, x.Points}
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"score": health.Score, "reasons": reasons, "alerts": alertsJSON(health.Alerts)})
}

func (h *HTTP) acknowledge(incident bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			fail(w, r, ErrNotFound)
			return
		}
		if err := h.svc.Acknowledge(r.Context(), id, incident, h.guard.Name(r.Context())); err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type settingJSON struct {
	Rule    Rule     `json:"rule"`
	Enabled bool     `json:"enabled"`
	OpenAt  *float64 `json:"openAt"`
	CloseAt *float64 `json:"closeAt"`
	Minutes *int     `json:"minutes"`
}

func (h *HTTP) settings(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		fail(w, r, ErrNotFound)
		return
	}
	list, err := h.svc.RoomSettings(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := make([]settingJSON, len(list))
	for i, s := range list {
		out[i] = settingJSON(s)
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func (h *HTTP) setSettings(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		fail(w, r, ErrNotFound)
		return
	}
	var in struct {
		Rules []settingJSON `json:"rules"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	list := make([]Setting, len(in.Rules))
	for i, s := range in.Rules {
		list[i] = Setting(s)
	}
	if err := h.svc.SetRoomSettings(r.Context(), h.guard.Viewer(r.Context()).ID, id, list); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, devices.ErrNotFound):
		platform.WriteProblem(w, http.StatusNotFound, "not_found", "")
	case errors.Is(err, ErrInvalidSettings):
		platform.WriteProblem(w, http.StatusUnprocessableEntity, "invalid_settings", "")
	default:
		platform.WriteInternalError(w, r, err)
	}
}
