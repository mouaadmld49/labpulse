// Package server assembles the modules into one HTTP server.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/go-chi/chi/v5"

	"labpulse/internal/server/audit"
	"labpulse/internal/server/auth"
	"labpulse/internal/server/platform"
)

// App is the assembled application.
type App struct {
	Auth    *auth.Service
	Handler chi.Router
}

// New wires every module.
func New(db *platform.DB, clock platform.Clock, cfg platform.Config) (*App, error) {
	accounts, err := auth.NewService(db, audit.New(db, clock), clock, cfg.SecretKey)
	if err != nil {
		return nil, err
	}

	r := chi.NewRouter()
	r.Use(recoverPanics)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		platform.WriteProblem(w, http.StatusNotFound, "not_found", "")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		platform.WriteProblem(w, http.StatusMethodNotAllowed, "method_not_allowed", "")
	})
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			platform.WriteProblem(w, http.StatusServiceUnavailable, "database_unavailable", "")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	r.Route("/api/v1", func(r chi.Router) {
		// Refuses cross-site writes, using Sec-Fetch-Site or Origin.
		csrf := http.NewCrossOriginProtection()
		csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			platform.WriteProblem(w, http.StatusForbidden, "cross_origin", "")
		}))
		r.Use(csrf.Handler)
		auth.NewHTTP(accounts, cfg.TrustProxy).Routes(r)
	})
	return &App{Auth: accounts, Handler: r}, nil
}

func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(v)
				}
				slog.ErrorContext(r.Context(), "panic", "path", r.URL.Path, "value", v, "stack", string(debug.Stack()))
				platform.WriteProblem(w, http.StatusInternalServerError, "internal", "")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
