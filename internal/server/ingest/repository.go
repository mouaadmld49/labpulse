package ingest

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"labpulse/internal/protocol"
	"labpulse/internal/server/ingest/ingestdb"
	"labpulse/internal/server/platform"
)

// delivery is what one agent sent in one request, already checked.
type delivery struct {
	device     uuid.UUID
	receivedAt time.Time
	minutes    []protocol.Minute
}

type repository struct{ db *platform.DB }

func (r repository) q(ctx context.Context) *ingestdb.Queries { return ingestdb.New(r.db.Conn(ctx)) }

// save stores several deliveries in one transaction. Everything is idempotent.
func (r repository) save(ctx context.Context, deliveries []delivery) error {
	var (
		minutes []ingestdb.InsertMinuteParams
		volumes []ingestdb.InsertVolumeParams
		days    []ingestdb.UpsertVolumeDayParams
		disks   []ingestdb.UpsertDiskHealthParams
		pending = map[ingestdb.MarkHourParams]bool{}
	)
	for _, d := range deliveries {
		for _, m := range d.minutes {
			start := m.Start.UTC()
			p := ingestdb.InsertMinuteParams{DeviceID: d.device, Minute: start, ReceivedAt: d.receivedAt, Samples: int16(m.Samples)} //nolint:gosec // checked: at most 60.
			p.CpuMin, p.CpuAvg, p.CpuMax = realStat(m.CPU)
			p.RamMin, p.RamAvg, p.RamMax = realStat(m.RAM)
			p.TempMin, p.TempAvg, p.TempMax = realStat(m.Temperature)
			minutes = append(minutes, p)
			pending[ingestdb.MarkHourParams{Hour: start.Truncate(time.Hour), DeviceID: d.device}] = true
			for _, v := range m.Volumes {
				volumes = append(volumes, ingestdb.InsertVolumeParams{DeviceID: d.device, Volume: v.Name, Minute: start, TotalBytes: v.TotalBytes, UsedBytes: v.UsedBytes})
				days = append(days, ingestdb.UpsertVolumeDayParams{
					DeviceID: d.device, Volume: v.Name, Day: pgtype.Date{Time: start.Truncate(24 * time.Hour), Valid: true},
					Minute: start, TotalBytes: v.TotalBytes, UsedBytes: v.UsedBytes,
				})
			}
			for _, h := range m.Disks {
				disks = append(disks, ingestdb.UpsertDiskHealthParams{DeviceID: d.device, Fingerprint: h.Fingerprint, Model: h.Model, Passed: h.Passed, CheckedAt: start})
			}
		}
	}
	hours := make([]ingestdb.MarkHourParams, 0, len(pending))
	for h := range pending {
		hours = append(hours, h)
	}
	// Same order as takePending, so the two never wait for each other.
	slices.SortFunc(hours, func(a, b ingestdb.MarkHourParams) int {
		return cmp.Or(a.Hour.Compare(b.Hour), slices.Compare(a.DeviceID[:], b.DeviceID[:]))
	})
	return r.db.InTx(ctx, func(ctx context.Context) error {
		q := r.q(ctx)
		// Marked first: the lock must be held while the minutes are written.
		if err := platform.ExecBatch(q.MarkHour(ctx, hours).Exec); err != nil {
			return err
		}
		if err := platform.ExecBatch(q.InsertMinute(ctx, minutes).Exec); err != nil {
			return err
		}
		if len(volumes) > 0 {
			if err := platform.ExecBatch(q.InsertVolume(ctx, volumes).Exec); err != nil {
				return err
			}
			if err := platform.ExecBatch(q.UpsertVolumeDay(ctx, days).Exec); err != nil {
				return err
			}
		}
		if len(disks) > 0 {
			return platform.ExecBatch(q.UpsertDiskHealth(ctx, disks).Exec)
		}
		return nil
	})
}

// summarise computes up to limit pending hours that are over at until.
func (r repository) summarise(ctx context.Context, until time.Time, limit int32) (int, error) {
	n := 0
	err := r.db.InTx(ctx, func(ctx context.Context) error {
		hours, err := r.q(ctx).TakePendingHours(ctx, ingestdb.TakePendingHoursParams{Until: until, MaxRows: limit})
		if err != nil || len(hours) == 0 {
			return err
		}
		n = len(hours)
		params := make([]ingestdb.SummariseHourParams, n)
		for i, h := range hours {
			params[i] = ingestdb.SummariseHourParams{Hour: h.Hour, DeviceID: h.DeviceID}
		}
		return platform.ExecBatch(r.q(ctx).SummariseHour(ctx, params).Exec)
	})
	return n, err
}

func (r repository) createPartitions(ctx context.Context, wanted []partition) error {
	for _, p := range wanted {
		if _, err := r.db.Conn(ctx).Exec(ctx, p.createSQL()); err != nil {
			return err
		}
	}
	return nil
}

func (r repository) dropExpired(ctx context.Context, now time.Time) error {
	rows, err := r.db.Conn(ctx).Query(ctx, `SELECT c.relname::text FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_class p ON p.oid = i.inhparent
		WHERE p.relname IN ('metrics_minute', 'volume_metrics', 'metrics_hour')`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, name := range names {
		if expired(name, now) {
			if _, err := r.db.Conn(ctx).Exec(ctx, `DROP TABLE `+pgx.Identifier{name}.Sanitize()); err != nil {
				return err
			}
		}
	}
	_, err = r.q(ctx).DeleteOldVolumeDays(ctx, pgtype.Date{Time: now.AddDate(0, -hourMonths, 0), Valid: true})
	return err
}
