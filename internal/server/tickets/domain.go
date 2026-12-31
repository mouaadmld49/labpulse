// Package tickets follows repairs, from the report to the end.
package tickets

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Kind of problem.
type Kind string

// Kinds. The first four are the buttons of the QR code page.
const (
	Screen  Kind = "screen"
	Input   Kind = "input" // keyboard or mouse
	NoBoot  Kind = "no_boot"
	Other   Kind = "other"
	Disk    Kind = "disk"
	Network Kind = "network"
)

// visitorKinds are offered to somebody without an account, in this order.
var visitorKinds = []Kind{Screen, Input, NoBoot, Other}

// Level is a first idea of impact and urgency, that a manager can change.
type Level struct{ Impact, Urgency int }

// A computer that cannot be used is more urgent than one that is uncomfortable.
var levels = map[Kind]Level{
	Screen: {2, 3}, NoBoot: {2, 3}, Disk: {2, 3}, Network: {2, 2}, Input: {2, 2}, Other: {2, 2},
}

func (l Level) valid() bool {
	return l.Impact >= 1 && l.Impact <= 3 && l.Urgency >= 1 && l.Urgency <= 3
}

// Priority is 7.9: 1 is the most urgent, 4 the least.
func (l Level) Priority() int {
	switch p := l.Impact * l.Urgency; {
	case p >= 9:
		return 1
	case p >= 6:
		return 2
	case p >= 3:
		return 3
	default:
		return 4
	}
}

// raised is one level more urgent, because an exam is near (7.9).
func raised(priority int) int { return max(1, priority-1) }

// Source tells where a ticket comes from.
type Source string

// Sources.
const (
	FromQR    Source = "qr"
	FromStaff Source = "staff"
	FromAlert Source = "alert"
)

// Status of a ticket.
type Status string

// Statuses.
const (
	Open       Status = "open"
	InProgress Status = "in_progress"
	Closed     Status = "closed"
)

// Outcomes of a closed ticket. Only a confirmed breakdown counts in the health score.
const (
	Fixed   = "fixed"
	NoFault = "no_fault"
)

// Errors.
var (
	ErrNotFound      = errors.New("ticket not found")
	ErrForbidden     = errors.New("not allowed on this ticket")
	ErrInvalid       = errors.New("invalid ticket data")
	ErrWrongStatus   = errors.New("not possible in the current status")
	ErrAlreadyOpen   = errors.New("another ticket of this kind is already open")
	ErrTooMany       = errors.New("too many reports")
	ErrPhotoTooLarge = errors.New("photo larger than 5 MB")
	ErrPhotoInvalid  = errors.New("not a JPEG or PNG photo")
	ErrPhotoLimit    = errors.New("the ticket already has ten photos")
)

// Retention periods of what may concern a person (decision D14).
const (
	nameLifetime  = 90 * 24 * time.Hour // after the report
	closeLifetime = 90 * 24 * time.Hour // after the end of the ticket
)

// Breakdowns older than this do not count in the health score.
const repairWindow = 90 * 24 * time.Hour

// Ticket is one repair.
type Ticket struct {
	ID       uuid.UUID
	Number   int64
	Device   uuid.UUID
	Label    string
	Room     *uuid.UUID
	Kind     Kind
	Source   Source
	Status   Status
	Level    Level
	Priority int
	// ExamSoon tells that Priority was raised because of an exam. The stored
	// priority does not change: everything goes back to normal after the exam.
	ExamSoon  bool
	Assignee  *uuid.UUID
	CreatedAt time.Time
	ClosedAt  *time.Time
	Outcome   string
}

// Person can be given a ticket.
type Person struct {
	ID   uuid.UUID
	Name string
	Role string
}

// Actor is the person who acts on a ticket.
type Actor struct {
	ID   uuid.UUID
	Name string
	// Manages is true for administrators and managers, who organise the work.
	Manages bool
	// Works is false for people who only look.
	Works bool
}

// Event is one line of the history.
type Event struct {
	At      time.Time
	Actor   string
	Kind    string
	Details Details
}

// Details of an event. Only the fields of its kind are filled in.
type Details struct {
	Text     string `json:"text,omitempty"`
	Person   string `json:"person,omitempty"`
	Priority int    `json:"priority,omitempty"`
	Outcome  string `json:"outcome,omitempty"`
	Rule     string `json:"rule,omitempty"`
}

// Report is what a visitor wrote.
type Report struct {
	At            time.Time
	Name, Comment string
}

// cleanText trims a text typed by a person. ok is false when it is too long.
func cleanText(s string, maxRunes int) (text string, ok bool) {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (r >= ' ' && r != 0x7f) {
			return r
		}
		return -1
	}, strings.ToValidUTF8(s, "")))
	return s, utf8.RuneCountInString(s) <= maxRunes
}
