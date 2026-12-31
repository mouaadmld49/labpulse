package tickets

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/server/devices"
	"labpulse/internal/server/platform"
)

// Guard protects the routes. Built from the auth module. The service itself
// decides what each person may do on each ticket.
type Guard struct {
	View       func(http.Handler) http.Handler
	Viewer     func(context.Context) devices.Viewer
	Actor      func(context.Context) Actor
	SeesDevice func(context.Context, uuid.UUID) error
}

// HTTP exposes the module to the staff.
type HTTP struct {
	svc   *Service
	guard Guard
}

// NewHTTP builds the handlers.
func NewHTTP(svc *Service, guard Guard) *HTTP { return &HTTP{svc, guard} }

// Routes registers the routes under /api/v1.
func (h *HTTP) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.guard.View)
		r.Get("/tickets", h.list)
		r.Post("/tickets", h.create)
		r.Get("/tickets/people", h.people)
		r.Get("/tickets/{id}", h.get)
		r.Get("/tickets/{id}/photos/{photo}", h.photo)
		r.Post("/tickets/{id}/photos", h.addPhoto)
		r.Post("/tickets/{id}/comments", h.comment)
		r.Put("/tickets/{id}/assignee", h.assign)
		r.Put("/tickets/{id}/priority", h.setPriority)
		r.Post("/tickets/{id}/start", h.start)
		r.Post("/tickets/{id}/close", h.closeTicket)
		r.Post("/tickets/{id}/reopen", h.reopen)
		r.Get("/devices/{id}/tickets", h.ofDevice)
	})
}

type ticketJSON struct {
	ID         uuid.UUID  `json:"id"`
	Number     int64      `json:"number"`
	DeviceID   uuid.UUID  `json:"deviceId"`
	Label      string     `json:"label"`
	RoomID     *uuid.UUID `json:"roomId"`
	Kind       Kind       `json:"kind"`
	Source     Source     `json:"source"`
	Status     Status     `json:"status"`
	Impact     int        `json:"impact"`
	Urgency    int        `json:"urgency"`
	Priority   int        `json:"priority"`
	ExamSoon   bool       `json:"examSoon"`
	AssigneeID *uuid.UUID `json:"assigneeId"`
	CreatedAt  time.Time  `json:"createdAt"`
	ClosedAt   *time.Time `json:"closedAt"`
	Outcome    *string    `json:"outcome"`
}

func toJSON(t Ticket) ticketJSON {
	out := ticketJSON{
		ID: t.ID, Number: t.Number, DeviceID: t.Device, Label: t.Label, RoomID: t.Room, Kind: t.Kind, Source: t.Source, Status: t.Status,
		Impact: t.Level.Impact, Urgency: t.Level.Urgency, Priority: t.Priority, ExamSoon: t.ExamSoon, AssigneeID: t.Assignee, CreatedAt: t.CreatedAt, ClosedAt: t.ClosedAt,
	}
	if t.Outcome != "" {
		out.Outcome = &t.Outcome
	}
	return out
}

type pageJSON struct {
	Items      []ticketJSON `json:"items"`
	NextCursor *string      `json:"nextCursor"`
}

func toPage(list []Ticket) pageJSON {
	out := pageJSON{Items: make([]ticketJSON, len(list))}
	for i, t := range list {
		out.Items[i] = toJSON(t)
	}
	return out
}

const pageSize = 50

func (h *HTTP) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := Filter{Closed: q.Get("status") == string(Closed), Mine: q.Get("mine") == "true", Limit: pageSize + 1}
	if text := q.Get("room"); text != "" {
		id, err := uuid.Parse(text)
		if err != nil {
			fail(w, r, ErrInvalid)
			return
		}
		f.Room = &id
	}
	if text := q.Get("cursor"); text != "" {
		raw, err := base64.RawURLEncoding.DecodeString(text)
		if err != nil || json.Unmarshal(raw, &f.After) != nil {
			platform.WriteProblem(w, http.StatusBadRequest, "invalid_cursor", "")
			return
		}
	}
	list, err := h.svc.List(r.Context(), h.guard.Viewer(r.Context()), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !f.Closed || len(list) <= pageSize {
		platform.WriteJSON(w, http.StatusOK, toPage(list))
		return
	}
	out, last := toPage(list[:pageSize]), list[pageSize-1]
	raw, err := json.Marshal(Cursor{*last.ClosedAt, last.ID})
	if err != nil {
		fail(w, r, err)
		return
	}
	next := base64.RawURLEncoding.EncodeToString(raw)
	out.NextCursor = &next
	platform.WriteJSON(w, http.StatusOK, out)
}

func (h *HTTP) ofDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.guard.SeesDevice(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	list, err := h.svc.OfDevice(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, toPage(list))
}

func (h *HTTP) people(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.People(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	type personJSON struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
		Role string    `json:"role"`
	}
	out := make([]personJSON, len(list))
	for i, p := range list {
		out[i] = personJSON(p)
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *HTTP) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceID uuid.UUID `json:"deviceId"`
		Kind     Kind      `json:"kind"`
		Comment  string    `json:"comment"`
		Rule     string    `json:"rule"`
	}
	actor := h.guard.Actor(r.Context())
	if !actor.Works {
		fail(w, r, ErrForbidden)
		return
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	t, err := h.svc.Create(r.Context(), h.guard.Viewer(r.Context()), actor, NewTicket{in.DeviceID, in.Kind, in.Comment, in.Rule})
	if err != nil {
		fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, toJSON(t))
}

func (h *HTTP) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	t, err := h.svc.Get(r.Context(), h.guard.Viewer(r.Context()), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	type eventJSON struct {
		At      time.Time `json:"at"`
		Actor   string    `json:"actor"`
		Kind    string    `json:"kind"`
		Details Details   `json:"details"`
	}
	type reportJSON struct {
		At      time.Time `json:"at"`
		Name    string    `json:"name"`
		Comment string    `json:"comment"`
	}
	out := struct {
		ticketJSON
		Events  []eventJSON  `json:"events"`
		Reports []reportJSON `json:"reports"`
		Photos  []uuid.UUID  `json:"photos"`
	}{toJSON(t.Ticket), make([]eventJSON, len(t.Events)), make([]reportJSON, len(t.Reports)), t.Photos}
	for i, e := range t.Events {
		out.Events[i] = eventJSON(e)
	}
	for i, x := range t.Reports {
		out.Reports[i] = reportJSON(x)
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

func (h *HTTP) photo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	photo, ok := pathID(w, r, "photo")
	if !ok {
		return
	}
	data, err := h.svc.Photo(r.Context(), h.guard.Viewer(r.Context()), id, photo)
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data) //nolint:gosec // a JPEG encoded by cleanPhoto, never the original file.
}

func (h *HTTP) addPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	// Checked before reading the file: nobody sends 5 MB for nothing.
	if !h.guard.Actor(r.Context()).Works {
		fail(w, r, ErrForbidden)
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(90 * time.Second))
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPhotoBytes))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		fail(w, r, ErrPhotoTooLarge)
		return
	}
	if err != nil {
		fail(w, r, ErrInvalid)
		return
	}
	h.done(w, r, h.svc.AddPhoto(r.Context(), h.guard.Viewer(r.Context()), h.guard.Actor(r.Context()), id, data))
}

// act reads the body in dst, when there is one, and runs an action on a ticket.
func (h *HTTP) act(w http.ResponseWriter, r *http.Request, dst any, action func(context.Context, devices.Viewer, Actor, uuid.UUID) error) {
	id, ok := pathID(w, r, "id")
	if !ok || dst != nil && !platform.ReadJSON(w, r, dst) {
		return
	}
	h.done(w, r, action(r.Context(), h.guard.Viewer(r.Context()), h.guard.Actor(r.Context()), id))
}

func (h *HTTP) comment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	h.act(w, r, &in, func(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID) error {
		return h.svc.Comment(ctx, v, a, id, in.Text)
	})
}

func (h *HTTP) assign(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID *uuid.UUID `json:"userId"`
	}
	h.act(w, r, &in, func(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID) error {
		return h.svc.Assign(ctx, v, a, id, in.UserID)
	})
}

func (h *HTTP) setPriority(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Impact  int `json:"impact"`
		Urgency int `json:"urgency"`
	}
	h.act(w, r, &in, func(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID) error {
		return h.svc.SetLevel(ctx, v, a, id, Level{in.Impact, in.Urgency})
	})
}

func (h *HTTP) start(w http.ResponseWriter, r *http.Request) { h.act(w, r, nil, h.svc.Start) }

func (h *HTTP) closeTicket(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Outcome string `json:"outcome"`
		Text    string `json:"text"`
	}
	h.act(w, r, &in, func(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID) error {
		return h.svc.Close(ctx, v, a, id, in.Outcome, in.Text)
	})
}

func (h *HTTP) reopen(w http.ResponseWriter, r *http.Request) { h.act(w, r, nil, h.svc.Reopen) }

func pathID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		platform.WriteProblem(w, http.StatusNotFound, "not_found", "")
	}
	return id, err == nil
}

func (h *HTTP) done(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var problems = []struct {
	err    error
	status int
	code   string
}{
	{ErrNotFound, http.StatusNotFound, "not_found"},
	{devices.ErrNotFound, http.StatusNotFound, "not_found"},
	{ErrForbidden, http.StatusForbidden, "forbidden"},
	{ErrInvalid, http.StatusUnprocessableEntity, "invalid_ticket"},
	{ErrWrongStatus, http.StatusConflict, "ticket_changed"},
	{ErrAlreadyOpen, http.StatusConflict, "ticket_already_open"},
	{ErrPhotoTooLarge, http.StatusRequestEntityTooLarge, "photo_too_large"},
	{ErrPhotoInvalid, http.StatusUnprocessableEntity, "photo_invalid"},
	{ErrPhotoLimit, http.StatusConflict, "photo_limit"},
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, p := range problems {
		if errors.Is(err, p.err) {
			platform.WriteProblem(w, p.status, p.code, "")
			return
		}
	}
	platform.WriteInternalError(w, r, err)
}
