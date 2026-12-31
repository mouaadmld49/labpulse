package ingest

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"labpulse/internal/server/platform"
)

// span is a period that can be displayed. Its step keeps a few hundred points.
type span struct {
	length, step time.Duration
	hourly       bool
}

var spans = map[string]span{
	"24h": {24 * time.Hour, 5 * time.Minute, false},
	"7d":  {7 * 24 * time.Hour, 30 * time.Minute, false},
	"12m": {365 * 24 * time.Hour, 24 * time.Hour, true},
}

// point is one step. Nil means that nothing was measured.
type point struct {
	at              time.Time
	cpu, ram, temps [3]*float32 // min, average, max
}

func (r repository) series(ctx context.Context, device uuid.UUID, s span, since time.Time) ([]point, error) {
	table, column, weight := "metrics_minute", "minute", "samples"
	if s.hourly {
		table, column, weight = "metrics_hour", "hour", "minutes"
	}
	stat := func(name string) string {
		return "min(" + name + "_min), (sum(" + name + "_avg * " + weight + ") / sum(" + weight + ") FILTER (WHERE " + name + "_avg IS NOT NULL))::real, max(" + name + "_max)"
	}
	// Only constants are assembled here; the values are parameters.
	rows, err := r.db.Conn(ctx).Query(ctx, "SELECT date_bin($2, "+column+", 'epoch'), "+stat("cpu")+", "+stat("ram")+", "+stat("temp")+
		" FROM "+table+" WHERE device_id = $1 AND "+column+" >= $3 GROUP BY 1 ORDER BY 1", device, s.step, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (point, error) {
		var p point
		err := row.Scan(&p.at, &p.cpu[0], &p.cpu[1], &p.cpu[2], &p.ram[0], &p.ram[1], &p.ram[2], &p.temps[0], &p.temps[1], &p.temps[2])
		return p, err
	})
}

// fill adds the missing steps, so that an interruption is drawn as a gap.
func fill(points []point, from, to time.Time, step time.Duration) []point {
	out, next := []point{}, 0
	for at := from.Truncate(step); !at.After(to); at = at.Add(step) {
		if next < len(points) && points[next].at.Equal(at) {
			out = append(out, points[next])
			next++
			continue
		}
		out = append(out, point{at: at})
	}
	return out
}

// Staff protects the routes used by people. Sees returns an error when the person
// may not see the computer.
type Staff struct {
	View func(http.Handler) http.Handler
	Sees func(ctx context.Context, device uuid.UUID) error
}

type statJSON struct {
	Min *float32 `json:"min"`
	Avg *float32 `json:"avg"`
	Max *float32 `json:"max"`
}

func toStat(v [3]*float32) statJSON { return statJSON{v[0], v[1], v[2]} }

// StaffRoutes registers the routes under /api/v1.
func (s *Service) StaffRoutes(r chi.Router, staff Staff) {
	device := func(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil || staff.Sees(r.Context(), id) != nil {
			platform.WriteProblem(w, http.StatusNotFound, "not_found", "")
			return id, false
		}
		return id, true
	}
	r.With(staff.View).Get("/devices/{id}/history", func(w http.ResponseWriter, r *http.Request) {
		id, ok := device(w, r)
		if !ok {
			return
		}
		sp, ok := spans[r.URL.Query().Get("span")]
		if !ok {
			platform.WriteProblem(w, http.StatusBadRequest, "invalid_span", "24h, 7d or 12m")
			return
		}
		now := s.clock.Now()
		since := now.Add(-sp.length).Truncate(sp.step)
		points, err := s.repo.series(r.Context(), id, sp, since)
		if err != nil {
			platform.WriteInternalError(w, r, err)
			return
		}
		type pointJSON struct {
			At          time.Time `json:"at"`
			CPU         statJSON  `json:"cpu"`
			RAM         statJSON  `json:"ram"`
			Temperature statJSON  `json:"temperature"`
		}
		out := []pointJSON{}
		for _, p := range fill(points, since, now, sp.step) {
			out = append(out, pointJSON{p.at, toStat(p.cpu), toStat(p.ram), toStat(p.temps)})
		}
		platform.WriteJSON(w, http.StatusOK, map[string]any{"points": out})
	})
	r.With(staff.View).Get("/devices/{id}/storage", func(w http.ResponseWriter, r *http.Request) {
		id, ok := device(w, r)
		if !ok {
			return
		}
		volumes, err := s.repo.q(r.Context()).LatestVolumes(r.Context(), id)
		disks, err2 := s.repo.q(r.Context()).DiskHealthOf(r.Context(), id)
		if err := errors.Join(err, err2); err != nil {
			platform.WriteInternalError(w, r, err)
			return
		}
		type volumeJSON struct {
			Name       string    `json:"name"`
			TotalBytes int64     `json:"totalBytes"`
			UsedBytes  int64     `json:"usedBytes"`
			At         time.Time `json:"at"`
		}
		type diskJSON struct {
			Model     string    `json:"model"`
			Passed    bool      `json:"passed"`
			CheckedAt time.Time `json:"checkedAt"`
		}
		out := struct {
			Volumes []volumeJSON `json:"volumes"`
			Disks   []diskJSON   `json:"disks"`
		}{[]volumeJSON{}, []diskJSON{}}
		for _, v := range volumes {
			out.Volumes = append(out.Volumes, volumeJSON{v.Volume, v.TotalBytes, v.UsedBytes, v.Minute})
		}
		for _, d := range disks {
			out.Disks = append(out.Disks, diskJSON{d.Model, d.Passed, d.CheckedAt})
		}
		platform.WriteJSON(w, http.StatusOK, out)
	})
}
