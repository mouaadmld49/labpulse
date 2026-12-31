// Package reports summarises a period for the school, on screen, in PDF and in Excel.
//
// Reports never name a person: neither visitors nor technicians. They describe
// computers, not the work of people.
package reports

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Errors.
var (
	ErrInvalid  = errors.New("invalid period, room or language")
	ErrNotFound = errors.New("room not found")
)

// Facts are the raw data of a period, read from the other modules.
type Facts struct {
	Rooms     []Room
	Computers []Computer // as they are now
	Alerts    []Alert    // opened during the period
	Incidents []uuid.UUID
	Tickets   []Ticket // open at some moment of the period
}

// Room of the school.
type Room struct {
	ID         uuid.UUID
	Code, Name string
}

// Computer as it is now.
type Computer struct {
	ID             uuid.UUID
	Label          string
	Room           uuid.UUID
	OS, CPU, Disks string
	MemoryBytes    int64
	PurchaseYear   *int
	Score          int
}

// Alert opened during the period.
type Alert struct {
	Device   uuid.UUID
	Label    string
	Room     *uuid.UUID
	Rule     string
	Critical bool
	At       time.Time
}

// Ticket open at some moment of the period.
type Ticket struct {
	Number    int64
	Device    uuid.UUID
	Label     string
	Room      *uuid.UUID
	Kind      string
	Priority  int
	Status    string
	Outcome   string
	CreatedAt time.Time
	ClosedAt  *time.Time
}

// Source reads the facts.
type Source interface {
	Facts(ctx context.Context, since, until, now time.Time) (Facts, error)
}

// Counts are the figures of a room or of the whole school.
type Counts struct {
	Computers int `json:"computers"`
	Alerts    int `json:"alerts"`
	Critical  int `json:"critical"`
	Incidents int `json:"incidents"`
	Opened    int `json:"opened"`
	Closed    int `json:"closed"`
	Repaired  int `json:"repaired"`
	StillOpen int `json:"stillOpen"`
	// RepairHours is the median time to repair; nil when nothing was repaired.
	// The median, because one ticket forgotten for a month would hide the rest.
	RepairHours *float64 `json:"repairHours"`
}

// Line is a named figure.
type Line struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// RoomLine is a room in the report.
type RoomLine struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Counts
}

// Weak is a computer that caused much trouble.
type Weak struct {
	Label   string `json:"label"`
	Tickets int    `json:"tickets"`
	Alerts  int    `json:"alerts"`
	Score   *int   `json:"score"`
}

// Report is the summary of a period.
type Report struct {
	Since, Until time.Time // Until is excluded
	MadeAt       time.Time
	Room         *Room
	Total        Counts
	Rooms        []RoomLine
	AlertKinds   []Line
	TicketKinds  []Line
	Weakest      []Weak

	tickets   []Ticket
	computers []Computer
}

const weakest = 10

func build(f Facts, room *Room, since, until, now time.Time) Report {
	keep := func(id *uuid.UUID) bool { return room == nil || id != nil && *id == room.ID }
	f.Rooms = slices.DeleteFunc(slices.Clone(f.Rooms), func(r Room) bool { return !keep(&r.ID) })
	f.Computers = slices.DeleteFunc(slices.Clone(f.Computers), func(c Computer) bool { return !keep(&c.Room) })
	f.Alerts = slices.DeleteFunc(slices.Clone(f.Alerts), func(a Alert) bool { return !keep(a.Room) })
	f.Incidents = slices.DeleteFunc(slices.Clone(f.Incidents), func(id uuid.UUID) bool { return !keep(&id) })
	f.Tickets = slices.DeleteFunc(slices.Clone(f.Tickets), func(t Ticket) bool { return !keep(t.Room) })

	r := Report{
		Since: since, Until: until, MadeAt: now, Room: room, Rooms: []RoomLine{},
		tickets: f.Tickets, computers: f.Computers,
	}
	r.Total = count(f, since, until, func(*uuid.UUID) bool { return true })
	for _, m := range f.Rooms {
		r.Rooms = append(r.Rooms, RoomLine{m.Code, m.Name, count(f, since, until, func(id *uuid.UUID) bool { return id != nil && *id == m.ID })})
	}
	r.AlertKinds = lines(f.Alerts, func(a Alert) (string, bool) { return a.Rule, true })
	r.TicketKinds = lines(f.Tickets, func(t Ticket) (string, bool) { return t.Kind, !t.CreatedAt.Before(since) })
	r.Weakest = weak(f, since)
	return r
}

func count(f Facts, since, until time.Time, in func(*uuid.UUID) bool) Counts {
	var c Counts
	for _, x := range f.Computers {
		if in(&x.Room) {
			c.Computers++
		}
	}
	for _, a := range f.Alerts {
		if in(a.Room) {
			c.Alerts++
			if a.Critical {
				c.Critical++
			}
		}
	}
	for _, id := range f.Incidents {
		if in(&id) {
			c.Incidents++
		}
	}
	var hours []float64
	for _, t := range f.Tickets {
		if !in(t.Room) {
			continue
		}
		if !t.CreatedAt.Before(since) {
			c.Opened++
		}
		if t.ClosedAt == nil || !t.ClosedAt.Before(until) {
			c.StillOpen++ // at the end of the period
			continue
		}
		c.Closed++
		if t.Outcome == "fixed" {
			c.Repaired++
			hours = append(hours, t.ClosedAt.Sub(t.CreatedAt).Hours())
		}
	}
	if n := len(hours); n > 0 {
		slices.Sort(hours)
		m := (hours[(n-1)/2] + hours[n/2]) / 2
		c.RepairHours = &m
	}
	return c
}

func lines[T any](list []T, key func(T) (string, bool)) []Line {
	counts := map[string]int{}
	for _, x := range list {
		if k, ok := key(x); ok {
			counts[k]++
		}
	}
	out := []Line{}
	for k, n := range counts {
		out = append(out, Line{k, n})
	}
	slices.SortFunc(out, func(a, b Line) int { return cmp.Or(b.Count-a.Count, cmp.Compare(a.Key, b.Key)) })
	return out
}

func weak(f Facts, since time.Time) []Weak {
	byID := map[uuid.UUID]*Weak{}
	get := func(id uuid.UUID, label string) *Weak {
		if byID[id] == nil {
			byID[id] = &Weak{Label: label}
		}
		return byID[id]
	}
	for _, t := range f.Tickets {
		if !t.CreatedAt.Before(since) && t.Outcome != "no_fault" {
			get(t.Device, t.Label).Tickets++
		}
	}
	for _, a := range f.Alerts {
		get(a.Device, a.Label).Alerts++
	}
	for _, c := range f.Computers {
		if w := byID[c.ID]; w != nil {
			w.Label, w.Score = c.Label, &c.Score
		}
	}
	out := []Weak{}
	for _, w := range byID {
		if w.Tickets+w.Alerts > 0 {
			out = append(out, *w)
		}
	}
	slices.SortFunc(out, func(a, b Weak) int {
		return cmp.Or(b.Tickets-a.Tickets, b.Alerts-a.Alerts, cmp.Compare(a.Label, b.Label))
	})
	return out[:min(len(out), weakest)]
}
