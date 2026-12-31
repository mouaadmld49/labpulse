package exam

import (
	"context"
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
	View, Check, Plan func(http.Handler) http.Handler
	Viewer            func(context.Context) devices.Viewer
	Name              func(context.Context) string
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
	r.With(h.guard.View).Get("/exams", h.list)
	r.With(h.guard.Plan).Post("/exams", h.plan)
	r.With(h.guard.Plan).Delete("/exams/{id}", h.cancel)
	r.With(h.guard.View).Get("/rooms/{id}/exam-checks", h.checks)
	r.With(h.guard.Check).Post("/rooms/{id}/exam-checks", h.check)
}

type summaryJSON struct {
	At    time.Time `json:"at"`
	Ready int       `json:"ready"`
	Total int       `json:"total"`
}

type examJSON struct {
	ID       uuid.UUID    `json:"id"`
	RoomID   uuid.UUID    `json:"roomId"`
	Name     string       `json:"name"`
	StartsAt time.Time    `json:"startsAt"`
	EndsAt   time.Time    `json:"endsAt"`
	By       string       `json:"by"`
	Near     bool         `json:"near"`
	Check    *summaryJSON `json:"check"`
}

func toExam(p Planned) examJSON {
	return examJSON{p.ID, p.Room, p.Name, p.StartsAt, p.EndsAt, p.By, p.Near, (*summaryJSON)(p.Check)}
}

type checkJSON struct {
	ID        uuid.UUID  `json:"id"`
	RoomID    uuid.UUID  `json:"roomId"`
	SessionID *uuid.UUID `json:"sessionId"`
	At        time.Time  `json:"at"`
	By        string     `json:"by"`
	Ready     int        `json:"ready"`
	Total     int        `json:"total"`
	Devices   []Result   `json:"devices"`
}

func toCheck(c Check) checkJSON {
	return checkJSON{c.ID, c.Room, c.Session, c.At, c.By, c.Ready, c.Total, c.Devices}
}

func (h *HTTP) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.List(r.Context(), h.guard.Viewer(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	out := make([]examJSON, len(list))
	for i, p := range list {
		out[i] = toExam(p)
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *HTTP) plan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RoomID   uuid.UUID `json:"roomId"`
		Name     string    `json:"name"`
		StartsAt time.Time `json:"startsAt"`
		EndsAt   time.Time `json:"endsAt"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	s, err := h.svc.Plan(r.Context(), h.guard.Viewer(r.Context()).ID, Session{
		Room: in.RoomID, Name: in.Name, StartsAt: in.StartsAt.UTC(), EndsAt: in.EndsAt.UTC(), By: h.guard.Name(r.Context()),
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, toExam(Planned{Session: s, Near: s.near(h.svc.clock.Now())}))
}

func (h *HTTP) cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Cancel(r.Context(), h.guard.Viewer(r.Context()).ID, id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTP) check(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	c, err := h.svc.Check(r.Context(), h.guard.Viewer(r.Context()), id, h.guard.Name(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, toCheck(c))
}

func (h *HTTP) checks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	list, err := h.svc.Checks(r.Context(), h.guard.Viewer(r.Context()), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := make([]checkJSON, len(list))
	for i, c := range list {
		out[i] = toCheck(c)
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		platform.WriteProblem(w, http.StatusNotFound, "not_found", "")
	}
	return id, err == nil
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		platform.WriteProblem(w, http.StatusNotFound, "not_found", "")
	case errors.Is(err, ErrInvalid):
		platform.WriteProblem(w, http.StatusUnprocessableEntity, "invalid_exam", "")
	default:
		platform.WriteInternalError(w, r, err)
	}
}
