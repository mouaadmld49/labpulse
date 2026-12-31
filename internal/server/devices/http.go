package devices

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/protocol"
	"labpulse/internal/server/platform"
)

type deviceKey struct{}

// HTTP exposes the module to agents.
type HTTP struct{ svc *Service }

// NewHTTP builds the handlers.
func NewHTTP(svc *Service) *HTTP { return &HTTP{svc: svc} }

// Routes registers the agent routes, on full paths.
func (h *HTTP) Routes(r chi.Router) {
	r.Post(protocol.PathEnroll, h.enroll)
	r.Group(func(r chi.Router) {
		r.Use(h.RequireAgent)
		r.Post(protocol.PathHeartbeat, h.heartbeat)
		r.Post(protocol.PathInventory, h.inventory)
		r.Post(protocol.PathGoodbye, h.goodbye)
	})
}

// RequireAgent accepts only a known, non-revoked agent.
func (h *HTTP) RequireAgent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			h.fail(w, r, ErrUnauthorized)
			return
		}
		id, err := h.svc.Authenticate(r.Context(), secret)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), deviceKey{}, id)))
	})
}

// DeviceID returns the computer authenticated by RequireAgent.
func DeviceID(ctx context.Context) uuid.UUID {
	id, _ := ctx.Value(deviceKey{}).(uuid.UUID)
	return id
}

func (h *HTTP) enroll(w http.ResponseWriter, r *http.Request) {
	var in protocol.EnrollRequest
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	out, err := h.svc.Enroll(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, out)
}

func (h *HTTP) heartbeat(w http.ResponseWriter, r *http.Request) {
	var in protocol.HeartbeatRequest
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	out, err := h.svc.Heartbeat(r.Context(), DeviceID(r.Context()), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

func (h *HTTP) inventory(w http.ResponseWriter, r *http.Request) {
	var in protocol.InventoryRequest
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	h.empty(w, r, h.svc.SaveInventory(r.Context(), DeviceID(r.Context()), in))
}

func (h *HTTP) goodbye(w http.ResponseWriter, r *http.Request) {
	var in protocol.GoodbyeRequest
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	h.empty(w, r, h.svc.Goodbye(r.Context(), DeviceID(r.Context()), in))
}

func (h *HTTP) empty(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTP) fail(w http.ResponseWriter, r *http.Request, err error) { writeError(w, r, err) }

var problems = []struct {
	err    error
	status int
	code   string
}{
	{ErrUnauthorized, http.StatusUnauthorized, "unknown_agent"},
	{ErrInvalidToken, http.StatusForbidden, "invalid_token"},
	{ErrInvalidCode, http.StatusUnprocessableEntity, "invalid_device_code"},
	{ErrInvalidMessage, http.StatusUnprocessableEntity, "invalid_message"},
	{ErrInvalidRoom, http.StatusUnprocessableEntity, "invalid_room"},
	{ErrInvalidHours, http.StatusUnprocessableEntity, "invalid_hours"},
	{ErrInvalidYear, http.StatusUnprocessableEntity, "invalid_year"},
	{ErrInvalidLayout, http.StatusUnprocessableEntity, "invalid_layout"},
	{ErrInvalidUses, http.StatusUnprocessableEntity, "invalid_uses"},
	{ErrRoomTaken, http.StatusConflict, "room_taken"},
	{ErrRoomNotEmpty, http.StatusConflict, "room_not_empty"},
	{ErrCodeTaken, http.StatusConflict, "code_taken"},
	{ErrNoSuchRoom, http.StatusNotFound, "no_such_room"},
	{ErrNotFound, http.StatusNotFound, "not_found"},
	{platform.ErrStopped, http.StatusServiceUnavailable, "stopping"},
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	for _, p := range problems {
		if errors.Is(err, p.err) {
			platform.WriteProblem(w, p.status, p.code, "")
			return
		}
	}
	platform.WriteInternalError(w, r, err)
}
