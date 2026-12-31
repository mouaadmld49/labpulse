package tickets

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"labpulse/internal/server/devices"
	"labpulse/internal/server/platform"
	"labpulse/internal/server/tickets/ticketsdb"
)

// Computers is what this module reads from the devices module.
type Computers interface {
	ByQR(ctx context.Context, code string) (devices.Target, error)
	Target(ctx context.Context, v devices.Viewer, id uuid.UUID) (devices.Target, error)
	VisibleRooms(ctx context.Context, v devices.Viewer) ([]uuid.UUID, bool, error)
}

// People lists who can be given a ticket.
type People interface {
	Assignable(ctx context.Context) ([]Person, error)
}

// Exams tells which rooms must be ready soon.
type Exams interface {
	NearRooms(ctx context.Context) (map[uuid.UUID]bool, error)
}

// Service holds the ticket rules.
type Service struct {
	exams     Exams
	db        *platform.DB
	computers Computers
	people    People
	outbox    *platform.Outbox
	clock     platform.Clock

	perComputer *platform.Limiter
	perAddress  *platform.Limiter
	everybody   *platform.Limiter
}

// NewService builds the service.
func NewService(db *platform.DB, computers Computers, people People, exams Exams, outbox *platform.Outbox, clock platform.Clock) *Service {
	const window = 10 * time.Minute
	return &Service{
		exams: exams, db: db, computers: computers, people: people, outbox: outbox, clock: clock,
		// A whole class may share one address, and several pupils one computer.
		perComputer: platform.NewLimiter(clock, 8, window),
		perAddress:  platform.NewLimiter(clock, 40, window),
		everybody:   platform.NewLimiter(clock, 200, window),
	}
}

func (s *Service) q(ctx context.Context) *ticketsdb.Queries { return ticketsdb.New(s.db.Conn(ctx)) }

// Events written to the outbox.
const (
	EventCreated = "TicketCreated"
	EventClosed  = "TicketClosed"
	EventChanged = "TicketChanged"
)

type outboxEvent struct {
	Ticket uuid.UUID `json:"ticket"`
}

func toTicket(t ticketsdb.Ticket) Ticket {
	out := Ticket{
		ID: t.ID, Number: t.Number, Device: t.DeviceID, Label: t.Label, Room: t.RoomID, Kind: Kind(t.Kind), Source: Source(t.Source),
		Status: Status(t.Status), Level: Level{int(t.Impact), int(t.Urgency)}, Priority: int(t.Priority), Assignee: t.AssigneeID,
		CreatedAt: t.CreatedAt, ClosedAt: t.ClosedAt,
	}
	if t.Outcome != nil {
		out.Outcome = *t.Outcome
	}
	return out
}

func toTickets(rows []ticketsdb.Ticket, err error) ([]Ticket, error) {
	out := make([]Ticket, len(rows))
	for i, t := range rows {
		out[i] = toTicket(t)
	}
	return out, err
}

// request describes a problem on a computer.
type request struct {
	target  devices.Target
	kind    Kind
	source  Source
	actor   string
	details Details
}

// create opens a ticket, or joins the one already open for the same problem.
func (s *Service) create(ctx context.Context, r request) (Ticket, error) {
	now := s.clock.Now()
	row, err := s.q(ctx).OpenTicketOf(ctx, ticketsdb.OpenTicketOfParams{DeviceID: r.target.ID, Kind: string(r.kind)})
	if err == nil {
		return toTicket(row), s.event(ctx, row.ID, r.actor, "reported", r.details)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Ticket{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Ticket{}, err
	}
	level := levels[r.kind]
	t := Ticket{
		ID: id, Device: r.target.ID, Label: r.target.Label, Room: r.target.Room, Kind: r.kind, Source: r.source,
		Status: Open, Level: level, Priority: level.Priority(), CreatedAt: now,
	}
	t.Number, err = s.q(ctx).InsertTicket(ctx, ticketsdb.InsertTicketParams{
		ID: id, DeviceID: t.Device, Label: t.Label, RoomID: t.Room, Kind: string(t.Kind), Source: string(t.Source),
		Impact: int16(level.Impact), Urgency: int16(level.Urgency), Priority: int16(t.Priority), CreatedAt: now, //nolint:gosec // from 1 to 4.
	})
	if errors.Is(err, pgx.ErrNoRows) { // somebody else has just opened it
		return s.create(ctx, r)
	}
	if err != nil {
		return Ticket{}, err
	}
	if err := s.event(ctx, id, r.actor, "created", r.details); err != nil {
		return Ticket{}, err
	}
	return t, s.outbox.Publish(ctx, EventCreated, outboxEvent{id})
}

func (s *Service) event(ctx context.Context, ticket uuid.UUID, actor, kind string, d Details) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return s.q(ctx).InsertEvent(ctx, ticketsdb.InsertEventParams{ID: id, TicketID: ticket, At: s.clock.Now(), ActorName: actor, Kind: kind, Details: data})
}

// VisitorReport is what the QR code page sends.
type VisitorReport struct {
	Kind          Kind
	Name, Comment string
	Photo         []byte
}

// Report records a problem seen by somebody without an account.
func (s *Service) Report(ctx context.Context, code, address string, in VisitorReport) error {
	target, err := s.computers.ByQR(ctx, code)
	if err != nil {
		return err
	}
	name, ok1 := cleanText(in.Name, 100)
	comment, ok2 := cleanText(in.Comment, 1000)
	if !slices.Contains(visitorKinds, in.Kind) || !ok1 || !ok2 {
		return ErrInvalid
	}
	if !s.perComputer.Take(target.ID.String()) || !s.perAddress.Take(address) || !s.everybody.Take("") {
		return ErrTooMany
	}
	var photo []byte
	if len(in.Photo) > 0 {
		if photo, err = cleanPhoto(in.Photo); err != nil {
			return err
		}
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		t, err := s.create(ctx, request{target: target, kind: in.Kind, source: FromQR})
		if err != nil {
			return err
		}
		if name != "" || comment != "" {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			p := ticketsdb.InsertReportParams{ID: id, TicketID: t.ID, CreatedAt: s.clock.Now()}
			if name != "" {
				p.Name = &name
			}
			if comment != "" {
				p.Comment = &comment
			}
			if err := s.q(ctx).InsertReport(ctx, p); err != nil {
				return err
			}
		}
		if photo != nil {
			// Beyond ten photos, the report still counts.
			if err := s.addPhoto(ctx, t.ID, "", photo); err != nil && !errors.Is(err, ErrPhotoLimit) {
				return err
			}
		}
		return s.outbox.Publish(ctx, EventChanged, outboxEvent{t.ID})
	})
}

func (s *Service) addPhoto(ctx context.Context, ticket uuid.UUID, actor string, jpeg []byte) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	n, err := s.q(ctx).InsertPhoto(ctx, ticketsdb.InsertPhotoParams{ID: id, TicketID: ticket, CreatedAt: s.clock.Now(), Jpeg: jpeg})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrPhotoLimit
	}
	return s.event(ctx, ticket, actor, "photo", Details{})
}

// NewTicket is a ticket opened by the staff.
type NewTicket struct {
	Device  uuid.UUID
	Kind    Kind
	Comment string
	// Rule is the alert that the ticket answers, if any.
	Rule string
}

// Create opens a ticket for a member of the staff.
func (s *Service) Create(ctx context.Context, v devices.Viewer, a Actor, in NewTicket) (Ticket, error) {
	comment, ok := cleanText(in.Comment, 2000)
	if _, known := levels[in.Kind]; !known || !ok || len(in.Rule) > 50 {
		return Ticket{}, ErrInvalid
	}
	target, err := s.computers.Target(ctx, v, in.Device)
	if err != nil {
		return Ticket{}, err
	}
	source := FromStaff
	if in.Rule != "" {
		source = FromAlert
	}
	var t Ticket
	return t, s.db.InTx(ctx, func(ctx context.Context) (err error) {
		t, err = s.create(ctx, request{target, in.Kind, source, a.Name, Details{Text: comment, Rule: in.Rule}})
		if err != nil {
			return err
		}
		return s.outbox.Publish(ctx, EventChanged, outboxEvent{t.ID})
	})
}

// access tells whether v sees a ticket: its room, or a ticket given to them.
type access struct {
	rooms []uuid.UUID
	all   bool
	id    uuid.UUID
}

func (s *Service) access(ctx context.Context, v devices.Viewer) (access, error) {
	rooms, all, err := s.computers.VisibleRooms(ctx, v)
	return access{rooms, all, v.ID}, err
}

func (a access) sees(t Ticket) bool {
	return a.all || t.Room != nil && slices.Contains(a.rooms, *t.Room) || t.Assignee != nil && *t.Assignee == a.id
}

// Filter chooses tickets.
type Filter struct {
	Closed bool
	Room   *uuid.UUID
	Mine   bool
	After  *Cursor
	Limit  int32
}

// Cursor is the place of the last closed ticket already read.
type Cursor struct {
	At time.Time
	ID uuid.UUID
}

// List returns the open tickets, the most urgent first, or a page of the closed
// ones, the newest first.
func (s *Service) List(ctx context.Context, v devices.Viewer, f Filter) ([]Ticket, error) {
	a, err := s.access(ctx, v)
	if err != nil {
		return nil, err
	}
	if f.Closed {
		p := ticketsdb.ListClosedTicketsParams{
			AllRooms: a.all, Rooms: append([]uuid.UUID{}, a.rooms...), Viewer: &v.ID, Room: f.Room, Mine: f.Mine,
			BeforeAt: s.clock.Now().AddDate(1, 0, 0), BeforeID: uuid.Max, MaxRows: f.Limit,
		}
		if f.After != nil {
			p.BeforeAt, p.BeforeID = f.After.At, f.After.ID
		}
		return toTickets(s.q(ctx).ListClosedTickets(ctx, p))
	}
	all, err := s.open(ctx)
	return slices.DeleteFunc(all, func(t Ticket) bool {
		return !a.sees(t) || f.Room != nil && (t.Room == nil || *t.Room != *f.Room) || f.Mine && (t.Assignee == nil || *t.Assignee != v.ID)
	}), err
}

// open returns the open tickets, sorted by the priority of the moment.
func (s *Service) open(ctx context.Context) ([]Ticket, error) {
	all, err := toTickets(s.q(ctx).ListOpenTickets(ctx))
	if err != nil {
		return nil, err
	}
	if err := s.raise(ctx, all); err != nil {
		return nil, err
	}
	slices.SortStableFunc(all, func(a, b Ticket) int {
		return cmp.Or(a.Priority-b.Priority, a.CreatedAt.Compare(b.CreatedAt))
	})
	return all, nil
}

// raise applies the end of 7.9 to open tickets.
func (s *Service) raise(ctx context.Context, list []Ticket) error {
	near, err := s.exams.NearRooms(ctx)
	for i := range list {
		if t := &list[i]; t.Status != Closed && t.Room != nil && near[*t.Room] {
			t.Priority, t.ExamSoon = raised(t.Priority), true
		}
	}
	return err
}

// UrgentDevices returns the computers with an open P1 or P2 ticket, before any
// raise: a check made early or late gives the same answer.
func (s *Service) UrgentDevices(ctx context.Context) (map[uuid.UUID]bool, error) {
	all, err := toTickets(s.q(ctx).ListOpenTickets(ctx))
	out := map[uuid.UUID]bool{}
	for _, t := range all {
		if t.Priority <= 2 {
			out[t.Device] = true
		}
	}
	return out, err
}

// During returns the tickets open at some moment between two dates.
func (s *Service) During(ctx context.Context, since, until time.Time) ([]Ticket, error) {
	return toTickets(s.q(ctx).TicketsDuring(ctx, ticketsdb.TicketsDuringParams{Since: since, Until: until}))
}

// RepairsByDevice is Repairs for every computer.
func (s *Service) RepairsByDevice(ctx context.Context) (map[uuid.UUID]int, error) {
	rows, err := s.q(ctx).RepairsByDevice(ctx, s.clock.Now().Add(-repairWindow))
	out := map[uuid.UUID]int{}
	for _, r := range rows {
		out[r.DeviceID] = int(r.Repairs)
	}
	return out, err
}

// OfDevice returns the latest tickets of a computer that v may see.
func (s *Service) OfDevice(ctx context.Context, device uuid.UUID) ([]Ticket, error) {
	list, err := toTickets(s.q(ctx).ListDeviceTickets(ctx, device))
	if err != nil {
		return nil, err
	}
	return list, s.raise(ctx, list)
}

// Repairs counts the confirmed breakdowns of the last 90 days, for the health score.
func (s *Service) Repairs(ctx context.Context, device uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountRepairs(ctx, ticketsdb.CountRepairsParams{DeviceID: device, Since: s.clock.Now().Add(-repairWindow)})
	return int(n), err
}

// Full is a ticket with everything about it.
type Full struct {
	Ticket
	Events  []Event
	Reports []Report
	Photos  []uuid.UUID
}

// Get returns one ticket.
func (s *Service) Get(ctx context.Context, v devices.Viewer, id uuid.UUID) (Full, error) {
	t, err := s.visible(ctx, v, id, false)
	if err != nil {
		return Full{}, err
	}
	one := []Ticket{t}
	if err := s.raise(ctx, one); err != nil {
		return Full{}, err
	}
	out := Full{Ticket: one[0], Events: []Event{}, Reports: []Report{}, Photos: []uuid.UUID{}}
	events, err := s.q(ctx).ListEvents(ctx, id)
	if err != nil {
		return Full{}, err
	}
	for _, e := range events {
		event := Event{At: e.At, Actor: e.ActorName, Kind: e.Kind}
		if err := json.Unmarshal(e.Details, &event.Details); err != nil {
			return Full{}, err
		}
		out.Events = append(out.Events, event)
	}
	reports, err := s.q(ctx).ListReports(ctx, id)
	if err != nil {
		return Full{}, err
	}
	text := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	for _, r := range reports {
		out.Reports = append(out.Reports, Report{r.CreatedAt, text(r.Name), text(r.Comment)})
	}
	photos, err := s.q(ctx).ListPhotos(ctx, id)
	for _, p := range photos {
		out.Photos = append(out.Photos, p.ID)
	}
	return out, err
}

func (s *Service) visible(ctx context.Context, v devices.Viewer, id uuid.UUID, lock bool) (Ticket, error) {
	read := s.q(ctx).GetTicket
	if lock {
		read = s.q(ctx).GetTicketForUpdate
	}
	row, err := read(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Ticket{}, ErrNotFound
	}
	if err != nil {
		return Ticket{}, err
	}
	a, err := s.access(ctx, v)
	if err != nil {
		return Ticket{}, err
	}
	if t := toTicket(row); a.sees(t) {
		return t, nil
	}
	return Ticket{}, ErrNotFound
}

// Photo returns a JPEG of a ticket that v may see.
func (s *Service) Photo(ctx context.Context, v devices.Viewer, ticket, id uuid.UUID) ([]byte, error) {
	if _, err := s.visible(ctx, v, ticket, false); err != nil {
		return nil, err
	}
	data, err := s.q(ctx).GetPhoto(ctx, ticketsdb.GetPhotoParams{ID: id, TicketID: ticket})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return data, err
}

// change runs one action on a locked ticket and announces it.
func (s *Service) change(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID, action func(context.Context, Ticket) error) error {
	if !a.Works {
		return ErrForbidden
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		t, err := s.visible(ctx, v, id, true)
		if err != nil {
			return err
		}
		if err := action(ctx, t); err != nil {
			return err
		}
		return s.outbox.Publish(ctx, EventChanged, outboxEvent{id})
	})
}

// Comment adds a note.
func (s *Service) Comment(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID, text string) error {
	text, ok := cleanText(text, 2000)
	if text == "" || !ok {
		return ErrInvalid
	}
	return s.change(ctx, v, a, id, func(ctx context.Context, _ Ticket) error {
		return s.event(ctx, id, a.Name, "comment", Details{Text: text})
	})
}

// AddPhoto adds a photo taken by the staff.
func (s *Service) AddPhoto(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID, data []byte) error {
	photo, err := cleanPhoto(data)
	if err != nil {
		return err
	}
	return s.change(ctx, v, a, id, func(ctx context.Context, t Ticket) error {
		if t.Status == Closed {
			return ErrWrongStatus
		}
		return s.addPhoto(ctx, id, a.Name, photo)
	})
}

// Assign gives a ticket to somebody, or to nobody. A technician may only take a
// free ticket, or leave their own.
func (s *Service) Assign(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID, to *uuid.UUID) error {
	return s.change(ctx, v, a, id, func(ctx context.Context, t Ticket) error {
		if t.Status == Closed {
			return ErrWrongStatus
		}
		own := t.Assignee != nil && *t.Assignee == a.ID
		takes := to != nil && *to == a.ID && t.Assignee == nil
		leaves := to == nil && own
		if !a.Manages && !takes && !leaves {
			return ErrForbidden
		}
		kind, details := "unassigned", Details{}
		if to != nil {
			people, err := s.people.Assignable(ctx)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(people, func(p Person) bool { return p.ID == *to })
			if i < 0 {
				return ErrInvalid
			}
			kind, details.Person = "assigned", people[i].Name
		}
		if err := s.q(ctx).SetAssignee(ctx, ticketsdb.SetAssigneeParams{ID: id, AssigneeID: to}); err != nil {
			return err
		}
		return s.event(ctx, id, a.Name, kind, details)
	})
}

// SetLevel changes impact and urgency, and so the priority. Managers only.
func (s *Service) SetLevel(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID, l Level) error {
	if !l.valid() {
		return ErrInvalid
	}
	return s.change(ctx, v, a, id, func(ctx context.Context, t Ticket) error {
		if !a.Manages {
			return ErrForbidden
		}
		if t.Status == Closed {
			return ErrWrongStatus
		}
		p := l.Priority()
		err := s.q(ctx).SetPriority(ctx, ticketsdb.SetPriorityParams{ID: id, Impact: int16(l.Impact), Urgency: int16(l.Urgency), Priority: int16(p)}) //nolint:gosec // from 1 to 4.
		if err != nil {
			return err
		}
		return s.event(ctx, id, a.Name, "priority", Details{Priority: p})
	})
}

// Start tells that the work has begun.
func (s *Service) Start(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID) error {
	return s.change(ctx, v, a, id, func(ctx context.Context, t Ticket) error {
		if t.Status != Open {
			return ErrWrongStatus
		}
		if err := s.q(ctx).SetStatus(ctx, ticketsdb.SetStatusParams{ID: id, Status: string(InProgress)}); err != nil {
			return err
		}
		return s.event(ctx, id, a.Name, "started", Details{})
	})
}

// Close ends a ticket and says whether there really was a breakdown.
func (s *Service) Close(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID, outcome, text string) error {
	text, ok := cleanText(text, 2000)
	if !ok || outcome != Fixed && outcome != NoFault {
		return ErrInvalid
	}
	return s.change(ctx, v, a, id, func(ctx context.Context, t Ticket) error {
		if t.Status == Closed {
			return ErrWrongStatus
		}
		now := s.clock.Now()
		if err := s.q(ctx).SetStatus(ctx, ticketsdb.SetStatusParams{ID: id, Status: string(Closed), ClosedAt: &now, Outcome: &outcome}); err != nil {
			return err
		}
		if err := s.event(ctx, id, a.Name, "closed", Details{Outcome: outcome, Text: text}); err != nil {
			return err
		}
		return s.outbox.Publish(ctx, EventClosed, outboxEvent{id})
	})
}

// Reopen continues a closed ticket when the problem is still there.
func (s *Service) Reopen(ctx context.Context, v devices.Viewer, a Actor, id uuid.UUID) error {
	return s.change(ctx, v, a, id, func(ctx context.Context, t Ticket) error {
		if t.Status != Closed {
			return ErrWrongStatus
		}
		err := s.q(ctx).SetStatus(ctx, ticketsdb.SetStatusParams{ID: id, Status: string(Open)})
		if platform.IsUniqueViolation(err, "tickets_one_open_idx") {
			return ErrAlreadyOpen
		}
		if err != nil {
			return err
		}
		return s.event(ctx, id, a.Name, "reopened", Details{})
	})
}

// People returns who can be given a ticket.
func (s *Service) People(ctx context.Context) ([]Person, error) { return s.people.Assignable(ctx) }

// Erase deletes what may concern a person once it is not useful any more.
func (s *Service) Erase(ctx context.Context) error {
	now := s.clock.Now()
	return s.db.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.q(ctx).EraseNames(ctx, now.Add(-nameLifetime)); err != nil {
			return err
		}
		if _, err := s.q(ctx).EraseComments(ctx, now.Add(-closeLifetime)); err != nil {
			return err
		}
		_, err := s.q(ctx).ErasePhotos(ctx, now.Add(-closeLifetime))
		return err
	})
}
