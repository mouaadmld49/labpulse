package server

import (
	"context"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/server/alerts"
	"labpulse/internal/server/devices"
	"labpulse/internal/server/exam"
	"labpulse/internal/server/ingest"
	"labpulse/internal/server/platform"
	"labpulse/internal/server/tickets"
)

// situation gathers, for the exam module, what the other modules know of a room.
type situation struct {
	devices *devices.Service
	metrics *ingest.Service
	alerts  *alerts.Service
	tickets *tickets.Service
	clock   platform.Clock
}

func (s situation) VisibleRooms(ctx context.Context, v devices.Viewer) ([]uuid.UUID, bool, error) {
	return s.devices.VisibleRooms(ctx, v)
}

func (s situation) Situation(ctx context.Context, room uuid.UUID) ([]exam.Computer, error) {
	rooms, err := s.devices.Rooms(ctx)
	if err != nil {
		return nil, err
	}
	known := false
	for _, r := range rooms {
		known = known || r.ID == room
	}
	if !known {
		return nil, exam.ErrNotFound
	}
	fleet, err := s.devices.Fleet(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := s.alerts.OpenRules(ctx)
	if err != nil {
		return nil, err
	}
	urgent, err := s.tickets.UrgentDevices(ctx)
	if err != nil {
		return nil, err
	}
	ramLimit, err := s.alerts.Limit(ctx, room, alerts.RAMHigh)
	if err != nil {
		return nil, err
	}
	diskLimit, err := s.alerts.Limit(ctx, room, alerts.DiskFull)
	if err != nil {
		return nil, err
	}
	// Two weeks: the disk of a computer that is off is still as full as it was.
	volumes, err := s.metrics.VolumeDays(ctx, s.clock.Now().Add(-14*24*time.Hour))
	if err != nil {
		return nil, err
	}
	out := []exam.Computer{}
	for _, c := range fleet {
		if c.Room == nil || *c.Room != room {
			continue
		}
		x := exam.Computer{
			ID: c.ID, Label: c.Label, On: c.Online, Missing: c.Missing || c.LastSeenAt == nil, Maintenance: c.Maintenance,
			CriticalAlert: alerts.HasCritical(rules[c.ID]), UrgentTicket: urgent[c.ID], RAMLimit: ramLimit, DiskLimit: diskLimit,
		}
		if c.RAM != nil {
			v := float64(*c.RAM)
			x.RAM = &v
		}
		if v, ok := ingest.Fullest(volumes[c.ID]); ok {
			x.Disk = &v.Percent
		}
		out = append(out, x)
	}
	return out, nil
}
