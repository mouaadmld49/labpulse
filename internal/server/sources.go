package server

import (
	"context"
	"strings"
	"time"

	"labpulse/internal/server/alerts"
	"labpulse/internal/server/devices"
	"labpulse/internal/server/reports"
	"labpulse/internal/server/tickets"
)

// sources gathers, for the reports module, the facts of a period.
type sources struct {
	devices *devices.Service
	alerts  *alerts.Service
	tickets *tickets.Service
}

func (s sources) Facts(ctx context.Context, since, until, now time.Time) (reports.Facts, error) {
	var f reports.Facts
	rooms, err := s.devices.Rooms(ctx)
	if err != nil {
		return f, err
	}
	for _, r := range rooms {
		f.Rooms = append(f.Rooms, reports.Room{ID: r.ID, Code: r.Code, Name: r.Name})
	}
	if f.Computers, err = s.computers(ctx, now); err != nil {
		return f, err
	}
	list, err := s.alerts.During(ctx, since, until)
	if err != nil {
		return f, err
	}
	for _, a := range list {
		f.Alerts = append(f.Alerts, reports.Alert{Device: a.Device, Label: a.Label, Room: a.Room, Rule: string(a.Rule), Critical: a.Severity == alerts.Critical, At: a.OpenedAt})
	}
	if f.Incidents, err = s.alerts.IncidentsDuring(ctx, since, until); err != nil {
		return f, err
	}
	repairs, err := s.tickets.During(ctx, since, until)
	if err != nil {
		return f, err
	}
	for _, t := range repairs {
		f.Tickets = append(f.Tickets, reports.Ticket{
			Number: t.Number, Device: t.Device, Label: t.Label, Room: t.Room, Kind: string(t.Kind), Priority: t.Priority,
			Status: string(t.Status), Outcome: t.Outcome, CreatedAt: t.CreatedAt, ClosedAt: t.ClosedAt,
		})
	}
	return f, nil
}

func (s sources) computers(ctx context.Context, now time.Time) ([]reports.Computer, error) {
	fleet, err := s.devices.Fleet(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := s.alerts.OpenRules(ctx)
	if err != nil {
		return nil, err
	}
	repairs, err := s.tickets.RepairsByDevice(ctx)
	if err != nil {
		return nil, err
	}
	hardware, err := s.devices.Inventories(ctx)
	if err != nil {
		return nil, err
	}
	out := []reports.Computer{}
	for _, c := range fleet {
		if c.Room == nil {
			continue
		}
		x := reports.Computer{ID: c.ID, Label: c.Label, Room: *c.Room, OS: c.OS, PurchaseYear: c.PurchaseYear}
		x.Score, _ = alerts.Score(rules[c.ID], c.PurchaseYear, repairs[c.ID], now)
		models := map[string][]string{}
		for _, p := range hardware[c.ID] {
			if p.Model != "" {
				models[p.Kind] = append(models[p.Kind], p.Model)
			}
			if p.Kind == "memory" {
				x.MemoryBytes += p.Bytes
			}
		}
		x.CPU, x.Disks = strings.Join(models["cpu"], ", "), strings.Join(models["disk"], ", ")
		out = append(out, x)
	}
	return out, nil
}
