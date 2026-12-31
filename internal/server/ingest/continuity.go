package ingest

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Continuity tells whether the minutes of a computer follow each other.
type Continuity struct {
	Received int
	Late     int       // kept by the agent during a cut, then sent
	Last     time.Time // newest minute
	Gaps     []Gap
}

// Gap is a time without measures, between two that were received.
type Gap struct{ From, To time.Time }

// Continuity looks at the minutes received since a date, for every computer.
// Minutes older than a week are already deleted.
func (s *Service) Continuity(ctx context.Context, since time.Time) (map[uuid.UUID]Continuity, error) {
	counts, err := s.repo.q(ctx).MinuteCounts(ctx, since)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]Continuity{}
	for _, c := range counts {
		out[c.DeviceID] = Continuity{Received: int(c.Received), Late: int(c.Late), Last: c.LastMinute}
	}
	gaps, err := s.repo.q(ctx).MinuteGaps(ctx, since)
	for _, g := range gaps {
		c := out[g.DeviceID]
		c.Gaps = append(c.Gaps, Gap{g.LastMinute.Add(time.Minute), g.NextMinute})
		out[g.DeviceID] = c
	}
	return out, err
}
