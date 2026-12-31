package ingest

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/protocol"
	"labpulse/internal/server/platform"
)

// Service receives, summarises and expires the measures.
type Service struct {
	repo    repository
	clock   platform.Clock
	batcher *platform.Batcher[delivery]
}

// NewService builds the service. Maintain must succeed once before any delivery,
// and Run must be started.
func NewService(db *platform.DB, clock platform.Clock) *Service {
	s := &Service{repo: repository{db}, clock: clock}
	s.batcher = platform.NewBatcher(50*time.Millisecond, 200, s.repo.save)
	return s
}

// Run groups the writes until ctx ends.
func (s *Service) Run(ctx context.Context) { s.batcher.Run(ctx) }

// Receive stores minutes and returns how many made no sense. It returns once the
// data is safely written.
func (s *Service) Receive(ctx context.Context, device uuid.UUID, minutes []protocol.Minute) (rejected int, err error) {
	now := s.clock.Now()
	d := delivery{device: device, receivedAt: now}
	for _, m := range minutes {
		if acceptable(m, now) {
			d.minutes = append(d.minutes, cleaned(m))
		} else {
			rejected++
		}
	}
	if rejected > 0 {
		slog.WarnContext(ctx, "minutes rejected", "device", device, "count", rejected)
	}
	if len(d.minutes) == 0 {
		return rejected, nil
	}
	return rejected, s.batcher.Submit(ctx, d)
}

// Maintain creates the coming partitions and deletes expired data.
func (s *Service) Maintain(ctx context.Context) error {
	now := s.clock.Now()
	if err := s.repo.createPartitions(ctx, wantedPartitions(now)); err != nil {
		return err
	}
	return s.repo.dropExpired(ctx, now)
}

// Summarise computes the hours that are over, and those completed by late data.
func (s *Service) Summarise(ctx context.Context) (int, error) {
	const group = 500
	total := 0
	for {
		n, err := s.repo.summarise(ctx, s.clock.Now().Add(-time.Hour-settle), group)
		total += n
		if err != nil || n < group {
			return total, err
		}
	}
}
