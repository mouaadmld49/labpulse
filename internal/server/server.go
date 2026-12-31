// Package server assembles the modules into one HTTP server.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the container has no time zones of its own

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/server/alerts"
	"labpulse/internal/server/audit"
	"labpulse/internal/server/auth"
	"labpulse/internal/server/devices"
	"labpulse/internal/server/exam"
	"labpulse/internal/server/ingest"
	"labpulse/internal/server/platform"
	"labpulse/internal/server/reports"
	"labpulse/internal/server/tickets"
	"labpulse/internal/server/updates"
)

// App is the assembled application.
type App struct {
	Auth    *auth.Service
	Devices *devices.Service
	Ingest  *ingest.Service
	Alerts  *alerts.Service
	Outbox  *platform.Outbox
	Tickets *tickets.Service
	Updates *updates.Service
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
	wg.Go(func() { every(ctx, time.Minute, "agent updates", a.Updates.Refresh) })
	wg.Go(func() { every(ctx, time.Hour, "visitor data", a.Tickets.Erase) })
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
	exams := exam.NewService(db, outbox, log, clock)
	repairs := tickets.NewService(db, computers, colleagues{accounts}, exams, outbox, clock)
	exams.SetRooms(situation{computers, metrics, watch, repairs, clock})
	outbox.Handle(func(_ context.Context, e platform.Event) error {
		switch {
		case strings.HasPrefix(e.Type, "Ticket"):
			computers.AnnounceTickets()
		case e.Type == exam.EventChanged:
			computers.AnnounceExams()
			computers.AnnounceTickets() // an exam changes their priority
		default:
			computers.AnnounceAlerts()
		}
		return nil
	})
	documents := reports.NewService(sources{computers, watch, repairs}, clock, location, cfg.Typst)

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
		}, devices.Address{PublicURL: cfg.PublicURL, CAURL: cfg.CAURL, QRURL: cfg.QRURL}).Routes(r)
		alerts.NewHTTP(watch, alerts.Guard{
			View: view, Handle: people.Require(auth.PermHandleAlerts), Manage: people.Require(auth.PermManageRooms),
			Viewer: viewer, Name: func(ctx context.Context) string { return auth.CurrentUser(ctx).DisplayName },
			PurchaseYear: func(ctx context.Context, id uuid.UUID) (*int, error) {
				d, _, err := computers.Device(ctx, viewer(ctx), id)
				return d.PurchaseYear, err
			},
			Repairs: repairs.Repairs,
		}).Routes(r)
		exam.NewHTTP(exams, exam.Guard{
			View: view, Check: people.Require(auth.PermCheckExam), Plan: people.Require(auth.PermPlanExam),
			Viewer: viewer, Name: func(ctx context.Context) string { return auth.CurrentUser(ctx).DisplayName },
		}).Routes(r)
		r.With(people.Require(auth.PermManageRooms)).Get("/system", systemStatus(cfg.BackupStatus, clock))
		documents.Routes(r, people.Require(auth.PermReports))
		tickets.NewHTTP(repairs, tickets.Guard{
			View: view, Viewer: viewer, Actor: func(ctx context.Context) tickets.Actor {
				u := auth.CurrentUser(ctx)
				return tickets.Actor{
					ID: u.ID, Name: u.DisplayName,
					Works: u.Role.Can(auth.PermWorkTickets), Manages: u.Role.Can(auth.PermOrganiseTickets),
				}
			},
			SeesDevice: func(ctx context.Context, id uuid.UUID) error { return computers.Sees(ctx, viewer(ctx), id) },
		}).Routes(r)
		metrics.StaffRoutes(r, ingest.Staff{View: view, Sees: func(ctx context.Context, id uuid.UUID) error {
			return computers.Sees(ctx, viewer(ctx), id)
		}})
	})
	tickets.NewPublic(repairs, cfg.TrustProxy).Routes(r)
	agents := devices.NewHTTP(computers)
	agents.Routes(r)
	offers := updates.NewService(cfg.UpdatesDir)
	computers.SetUpdates(offers.Available)
	offers.Routes(r, agents.RequireAgent, func(ctx context.Context) (string, error) {
		return computers.System(ctx, devices.DeviceID(ctx))
	})
	metrics.Routes(r, ingest.Agents{Require: agents.RequireAgent, DeviceID: devices.DeviceID})
	return &App{Auth: accounts, Devices: computers, Ingest: metrics, Alerts: watch, Outbox: outbox, Tickets: repairs, Updates: offers, Handler: r}, nil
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

// colleagues gives the tickets module the people it may assign.
type colleagues struct{ accounts *auth.Service }

func (c colleagues) Assignable(ctx context.Context) ([]tickets.Person, error) {
	list, err := c.accounts.Colleagues(ctx)
	out := make([]tickets.Person, len(list))
	for i, p := range list {
		out[i] = tickets.Person{ID: p.ID, Name: p.Name, Role: string(p.Role)}
	}
	return out, err
}
