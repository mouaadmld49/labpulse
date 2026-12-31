package reports

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/server/platform"
)

// Service makes the reports.
type Service struct {
	source   Source
	clock    platform.Clock
	location *time.Location
	typst    string
}

// NewService builds the service. typst is the path of the program.
func NewService(source Source, clock platform.Clock, location *time.Location, typst string) *Service {
	return &Service{source, clock, location, typst}
}

const maxPeriod = 400 * 24 * time.Hour // a school year, with a margin

// Make computes the report of a period, given by its first and last days.
func (s *Service) Make(ctx context.Context, from, to string, room *uuid.UUID) (Report, error) {
	first, err1 := time.ParseInLocation(time.DateOnly, from, s.location)
	last, err2 := time.ParseInLocation(time.DateOnly, to, s.location)
	now := s.clock.Now()
	if err1 != nil || err2 != nil || last.Before(first) || last.Sub(first) > maxPeriod || first.After(now) {
		return Report{}, ErrInvalid
	}
	until := last.AddDate(0, 0, 1) // the last day is included
	facts, err := s.source.Facts(ctx, first.UTC(), until.UTC(), now)
	if err != nil {
		return Report{}, err
	}
	var only *Room
	if room != nil {
		for _, r := range facts.Rooms {
			if r.ID == *room {
				only = &r
			}
		}
		if only == nil {
			return Report{}, ErrNotFound
		}
	}
	return build(facts, only, first, until, now), nil
}

// Routes registers the routes under /api/v1, all behind allowed.
func (s *Service) Routes(r chi.Router, allowed func(http.Handler) http.Handler) {
	r.With(allowed).Get("/reports", s.show)
	r.With(allowed).Get("/reports/file", s.download)
}

func (s *Service) fromRequest(w http.ResponseWriter, r *http.Request) (Report, bool) {
	q := r.URL.Query()
	var room *uuid.UUID
	if text := q.Get("room"); text != "" {
		id, err := uuid.Parse(text)
		if err != nil {
			fail(w, r, ErrInvalid)
			return Report{}, false
		}
		room = &id
	}
	report, err := s.Make(r.Context(), q.Get("from"), q.Get("to"), room)
	if err != nil {
		fail(w, r, err)
		return Report{}, false
	}
	return report, true
}

func (s *Service) show(w http.ResponseWriter, r *http.Request) {
	report, ok := s.fromRequest(w, r)
	if !ok {
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{
		"total": report.Total, "rooms": report.Rooms, "alertKinds": report.AlertKinds,
		"ticketKinds": report.TicketKinds, "weakest": report.Weakest,
	})
}

func (s *Service) download(w http.ResponseWriter, r *http.Request) {
	t, ok := languages[r.URL.Query().Get("lang")]
	format := r.URL.Query().Get("format")
	if !ok || format != "pdf" && format != "xlsx" {
		fail(w, r, ErrInvalid)
		return
	}
	report, ok := s.fromRequest(w, r)
	if !ok {
		return
	}
	var data []byte
	var err error
	kind := "application/pdf"
	if format == "pdf" {
		data, err = pdf(r.Context(), s.typst, layout(report, t, s.location))
	} else {
		kind = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		data, err = excel(report, t, s.location)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Disposition", `attachment; filename="`+fileName(report, s.location, format)+`"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data) //nolint:gosec // a file that the browser downloads, with its real type.
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		platform.WriteProblem(w, http.StatusUnprocessableEntity, "invalid_report", "")
	case errors.Is(err, ErrNotFound):
		platform.WriteProblem(w, http.StatusNotFound, "not_found", "")
	default:
		platform.WriteInternalError(w, r, err)
	}
}
