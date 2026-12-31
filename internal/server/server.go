// Package server assembles the modules into one HTTP server.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync"
	"time"
	_ "time/tzdata" // the container has no time zones of its own

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/server/alerts"
	"labpulse/internal/server/audit"
	"labpulse/internal/server/auth"
	"labpulse/internal/server/devices"
	"labpulse/internal/server/ingest"
	"labpulse/internal/server/platform"
)

// App is the assembled application.
type App struct {
	Auth    *auth.Service
	Devices *devices.Service
	Ingest  *ingest.Service
	Alerts  *alerts.Service
	Outbox  *platform.Outbox
	Handler chi.Router
}

// Run does the background work until ctx ends. The HTTP server must be stopped
// first, so that every request in progress gets its answer.
func (a *App) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { a.Devices.Run(ctx) })
	wg.Go(func() { a.Devices.Watch(ctx) })
	wg.Go(func() { a.Ingest.Run(ctx) })
	wg.Go(func() { every(ctx, 10*time.Second, "missing computers", a.Alerts.EvaluatePresence) })
	wg.Go(func() { every(ctx, time.Minute, "alerts", a.Alerts.EvaluateMeasures) })
	wg.Go(func() { every(ctx, time.Hour, "disk forecasts", a.Alerts.EvaluateForecasts) })
	wg.Go(func() { every(ctx, time.Second, "events", ignoreCount(a.Outbox.Deliver)) })
	wg.Go(func() { every(ctx, time.Hour, "old events", a.Outbox.Clean) })
	wg.Go(func() { every(ctx, time.Minute, "hourly summary", ignoreCount(a.Ingest.Summarise)) })
	wg.Go(func() { every(ctx, time.Hour, "partitions", a.Ingest.Maintain) })
	wg.Go(func() { every(ctx, time.Hour, "session cleaning", ignoreCount(a.Auth.CleanSessions)) })
	wg.Wait()
}

func every(ctx context.Context, d time.Duration, name string, job func(context.Context) error) {
	for {
		if err := job(ctx); err != nil && ctx.Err() == nil {
			slog.Error("background job failed", "job", name, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(d):
		}
	}
}

func ignoreCount[N int | int64](job func(context.Context) (N, error)) func(context.Context) error {
	return func(ctx context.Context) error { _, err := job(ctx); return err }
}

// New wires every module.
func New(db *platform.DB, clock platform.Clock, cfg platform.Config) (*App, error) {
	log := audit.New(db, clock)
	accounts, err := auth.NewService(db, log, clock, cfg.SecretKey)
	if err != nil {
		return nil, err
	}
	// Opening hours follow the legal time of Morocco. The database of time zones is
	// inside the program: Morocco changed its rules in September 2026.
	location, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		return nil, err
	}
	computers := devices.NewService(db, log, clock, location)
	metrics := ingest.NewService(db, clock)
	outbox := platform.NewOutbox(db, clock)
	watch := alerts.NewService(db, computers, metrics, outbox, log, clock)
	computers.SetAlertSource(watch)
	outbox.Handle(func(context.Context, platform.Event) error { computers.AnnounceAlerts(); return nil })

	people := auth.NewHTTP(accounts, cfg.TrustProxy)
	viewer := func(ctx context.Context) devices.Viewer {
		u := auth.CurrentUser(ctx)
		return devices.Viewer{ID: u.ID, AllRooms: u.Role.SeesAllRooms()}
	}
	view := people.Require(auth.PermView)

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
		people.Routes(r)
		devices.NewStaffHTTP(computers, devices.Guard{
			View: view, Maintain: people.Require(auth.PermMaintain), Manage: people.Require(auth.PermManageRooms),
			Viewer: viewer, StillAllowed: people.StillAllowed(auth.PermView),
		}, devices.Address{PublicURL: cfg.PublicURL, CAURL: cfg.CAURL}).Routes(r)
		alerts.NewHTTP(watch, alerts.Guard{
			View: view, Handle: people.Require(auth.PermHandleAlerts), Manage: people.Require(auth.PermManageRooms),
			Viewer: viewer, Name: func(ctx context.Context) string { return auth.CurrentUser(ctx).DisplayName },
			PurchaseYear: func(ctx context.Context, id uuid.UUID) (*int, error) {
				d, _, err := computers.Device(ctx, viewer(ctx), id)
				return d.PurchaseYear, err
			},
		}).Routes(r)
		metrics.StaffRoutes(r, ingest.Staff{View: view, Sees: func(ctx context.Context, id uuid.UUID) error {
			return computers.Sees(ctx, viewer(ctx), id)
		}})
	})
	agents := devices.NewHTTP(computers)
	agents.Routes(r)
	metrics.Routes(r, ingest.Agents{Require: agents.RequireAgent, DeviceID: devices.DeviceID})
	return &App{Auth: accounts, Devices: computers, Ingest: metrics, Alerts: watch, Outbox: outbox, Handler: r}, nil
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
