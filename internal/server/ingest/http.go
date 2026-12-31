package ingest

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/protocol"
	"labpulse/internal/server/platform"
)

// Agents authenticates agents. Implemented by the devices module.
type Agents struct {
	Require  func(http.Handler) http.Handler
	DeviceID func(context.Context) uuid.UUID
}

// Routes registers the agent route.
func (s *Service) Routes(r chi.Router, agents Agents) {
	r.With(agents.Require).Post(protocol.PathMetrics, func(w http.ResponseWriter, r *http.Request) {
		var in protocol.MetricsRequest
		if !platform.ReadJSONLimit(w, r, &in, 512<<10) {
			return
		}
		if len(in.Minutes) == 0 || len(in.Minutes) > protocol.MaxMinutes {
			platform.WriteProblem(w, http.StatusUnprocessableEntity, "invalid_message", "1 to 60 minutes")
			return
		}
		rejected, err := s.Receive(r.Context(), agents.DeviceID(r.Context()), in.Minutes)
		switch {
		case errors.Is(err, platform.ErrStopped):
			platform.WriteProblem(w, http.StatusServiceUnavailable, "stopping", "")
		case err != nil:
			platform.WriteInternalError(w, r, err)
		default:
			platform.WriteJSON(w, http.StatusOK, protocol.MetricsResponse{Rejected: rejected})
		}
	})
}
