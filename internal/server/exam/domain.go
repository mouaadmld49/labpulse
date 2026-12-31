// Package exam prepares a room before an exam.
package exam

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Errors.
var (
	ErrNotFound = errors.New("exam or room not found")
	ErrInvalid  = errors.New("invalid exam")
)

// Horizon is how long before an exam the tickets of its room become more urgent.
const Horizon = 48 * time.Hour

// Session is a planned exam.
type Session struct {
	ID       uuid.UUID
	Room     uuid.UUID
	Name     string
	StartsAt time.Time
	EndsAt   time.Time
	By       string
}

// near tells whether the room must be ready soon, or is being used right now.
func (s Session) near(now time.Time) bool {
	return now.Before(s.EndsAt) && s.StartsAt.Sub(now) <= Horizon
}

// Problem is a reason why a computer is not ready.
type Problem string

// Problems, in the order shown to people.
const (
	Off         Problem = "off"
	Unreachable Problem = "unreachable"
	Maintenance Problem = "maintenance"
	Critical    Problem = "critical_alert"
	DiskFull    Problem = "disk_full"
	RAMHigh     Problem = "ram_high"
	OpenTicket  Problem = "ticket"
)

// Computer is what is known about a computer at the time of the check.
type Computer struct {
	ID    uuid.UUID
	Label string

	On, Missing, Maintenance bool
	CriticalAlert            bool
	UrgentTicket             bool
	// Nil means not measured, which is not a problem in itself.
	RAM, Disk           *float64
	RAMLimit, DiskLimit float64
}

// problems is the rule "ready for an exam" (decision D19). No problem means ready.
func (c Computer) problems() []Problem {
	out := []Problem{}
	add := func(when bool, p Problem) {
		if when {
			out = append(out, p)
		}
	}
	add(c.Maintenance, Maintenance)
	add(!c.On && c.Missing, Unreachable)
	add(!c.On && !c.Missing, Off)
	add(c.CriticalAlert, Critical)
	add(c.Disk != nil && *c.Disk >= c.DiskLimit, DiskFull)
	add(c.On && c.RAM != nil && *c.RAM >= c.RAMLimit, RAMHigh)
	add(c.UrgentTicket, OpenTicket)
	return out
}

// Result is a computer in a check.
type Result struct {
	ID       uuid.UUID `json:"id"`
	Label    string    `json:"label"`
	Problems []Problem `json:"problems"`
}

// Check is the answer to "is this room ready?".
type Check struct {
	ID      uuid.UUID
	Room    uuid.UUID
	Session *uuid.UUID
	At      time.Time
	By      string
	Ready   int
	Total   int
	Devices []Result
}

func evaluate(computers []Computer) (results []Result, ready int) {
	results = make([]Result, len(computers))
	for i, c := range computers {
		results[i] = Result{c.ID, c.Label, c.problems()}
		if len(results[i].Problems) == 0 {
			ready++
		}
	}
	return results, ready
}
