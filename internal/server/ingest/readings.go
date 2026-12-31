package ingest

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"labpulse/internal/server/ingest/ingestdb"
)

// Reading is one measured minute, or one hour.
type Reading struct {
	At               time.Time
	RAM, Temperature *float32
}

// VolumeDay is the last use of a volume measured in a day.
type VolumeDay struct {
	Volume  string
	Day, At time.Time
	Percent float64
}

// Recent returns the minutes after since, in order, for every computer.
func (s *Service) Recent(ctx context.Context, since time.Time) (map[uuid.UUID][]Reading, error) {
	rows, err := s.repo.q(ctx).RecentMinutes(ctx, since)
	out := map[uuid.UUID][]Reading{}
	for _, r := range rows {
		out[r.DeviceID] = append(out[r.DeviceID], Reading{r.Minute, r.RamAvg, r.TempAvg})
	}
	return out, err
}

// TemperatureHours returns the hourly temperatures of one computer, in order.
func (s *Service) TemperatureHours(ctx context.Context, device uuid.UUID, since time.Time) ([]Reading, error) {
	rows, err := s.repo.q(ctx).TemperatureHours(ctx, ingestdb.TemperatureHoursParams{DeviceID: device, Since: since})
	out := make([]Reading, len(rows))
	for i, r := range rows {
		out[i] = Reading{At: r.Hour, Temperature: &r.Temp}
	}
	return out, err
}

// VolumeDays returns the daily use of the volumes of every computer, in order.
func (s *Service) VolumeDays(ctx context.Context, since time.Time) (map[uuid.UUID][]VolumeDay, error) {
	rows, err := s.repo.q(ctx).VolumeDays(ctx, pgtype.Date{Time: since, Valid: true})
	out := map[uuid.UUID][]VolumeDay{}
	for _, r := range rows {
		out[r.DeviceID] = append(out[r.DeviceID], VolumeDay{r.Volume, r.Day.Time, r.Minute, 100 * float64(r.UsedBytes) / float64(r.TotalBytes)})
	}
	return out, err
}

// FailingDisks returns the model of one failing disk for each computer concerned.
func (s *Service) FailingDisks(ctx context.Context) (map[uuid.UUID]string, error) {
	rows, err := s.repo.q(ctx).FailingDisks(ctx)
	out := map[uuid.UUID]string{}
	for _, r := range rows {
		out[r.DeviceID] = r.Model
	}
	return out, err
}

// Fullest returns the fullest volume, using the latest value of each.
func Fullest(days []VolumeDay) (best VolumeDay, ok bool) {
	latest := map[string]VolumeDay{}
	for _, d := range days { // in order of time
		latest[d.Volume] = d
	}
	for _, d := range latest {
		if !ok || d.Percent > best.Percent || d.Percent == best.Percent && d.Volume < best.Volume {
			best, ok = d, true
		}
	}
	return best, ok
}
