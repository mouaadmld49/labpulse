package exam

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"labpulse/internal/server/audit"
	"labpulse/internal/server/devices"
	"labpulse/internal/server/exam/examdb"
	"labpulse/internal/server/platform"
)

// Rooms reads the situation of a room through the other modules.
type Rooms interface {
	VisibleRooms(ctx context.Context, v devices.Viewer) ([]uuid.UUID, bool, error)
	// Situation returns the computers of a room, or ErrNotFound.
	Situation(ctx context.Context, room uuid.UUID) ([]Computer, error)
}

// AuditLog records administration actions.
type AuditLog interface {
	Record(ctx context.Context, e audit.Entry) error
}

// Service plans exams and checks rooms.
type Service struct {
	db     *platform.DB
	rooms  Rooms
	outbox *platform.Outbox
	audit  AuditLog
	clock  platform.Clock
}

// NewService builds the service.
func NewService(db *platform.DB, outbox *platform.Outbox, log AuditLog, clock platform.Clock) *Service {
	return &Service{db: db, outbox: outbox, audit: log, clock: clock}
}

// SetRooms must be called before use: the tickets module, which is part of the
// situation, itself asks this one which exams are near.
func (s *Service) SetRooms(r Rooms) { s.rooms = r }

func (s *Service) q(ctx context.Context) *examdb.Queries { return examdb.New(s.db.Conn(ctx)) }

// EventChanged is written to the outbox when an exam or a check changes.
const EventChanged = "ExamChanged"

func (s *Service) visible(ctx context.Context, v devices.Viewer) (func(uuid.UUID) bool, error) {
	rooms, all, err := s.rooms.VisibleRooms(ctx, v)
	allowed := map[uuid.UUID]bool{}
	for _, id := range rooms {
		allowed[id] = true
	}
	return func(id uuid.UUID) bool { return all || allowed[id] }, err
}

// Plan adds an exam.
func (s *Service) Plan(ctx context.Context, actor uuid.UUID, in Session) (Session, error) {
	in.Name = strings.TrimSpace(in.Name)
	now := s.clock.Now()
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 100 || !utf8.ValidString(in.Name) || strings.ContainsRune(in.Name, 0) ||
		!in.EndsAt.After(in.StartsAt) || in.EndsAt.Sub(in.StartsAt) > 14*24*time.Hour || !in.EndsAt.After(now) || in.StartsAt.After(now.AddDate(2, 0, 0)) {
		return Session{}, ErrInvalid
	}
	var err error
	if in.ID, err = uuid.NewV7(); err != nil {
		return Session{}, err
	}
	return in, s.db.InTx(ctx, func(ctx context.Context) error {
		_, err := s.q(ctx).InsertSession(ctx, examdb.InsertSessionParams{
			ID: in.ID, RoomID: in.Room, Name: in.Name, StartsAt: in.StartsAt, EndsAt: in.EndsAt, CreatedBy: in.By, CreatedAt: now,
		})
		if platform.IsForeignKeyViolation(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return s.record(ctx, actor, "exam.planned", in.ID)
	})
}

// Cancel removes a planned exam. Its checks stay.
func (s *Service) Cancel(ctx context.Context, actor, id uuid.UUID) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		now := s.clock.Now()
		n, err := s.q(ctx).CancelSession(ctx, examdb.CancelSessionParams{ID: id, CancelledAt: &now})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, actor, "exam.cancelled", id)
	})
}

func (s *Service) record(ctx context.Context, actor uuid.UUID, action string, id uuid.UUID) error {
	if err := s.audit.Record(ctx, audit.Entry{Actor: &actor, Action: action, TargetType: "exam", TargetID: id.String()}); err != nil {
		return err
	}
	return s.outbox.Publish(ctx, EventChanged, map[string]any{"exam": id})
}

func (s *Service) sessions(ctx context.Context, since time.Time) ([]Session, error) {
	rows, err := s.q(ctx).ListSessions(ctx, since)
	out := make([]Session, len(rows))
	for i, r := range rows {
		out[i] = Session{r.ID, r.RoomID, r.Name, r.StartsAt, r.EndsAt, r.CreatedBy}
	}
	return out, err
}

// Planned is an exam with the result of its latest check, if any.
type Planned struct {
	Session
	Near  bool
	Check *Summary
}

// Summary is the result of a check, without the details.
type Summary struct {
	At           time.Time
	Ready, Total int
}

// List returns the exams to come, and those that ended less than a week ago.
func (s *Service) List(ctx context.Context, v devices.Viewer) ([]Planned, error) {
	sees, err := s.visible(ctx, v)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	all, err := s.sessions(ctx, now.AddDate(0, 0, -7))
	if err != nil {
		return nil, err
	}
	out, ids := []Planned{}, []uuid.UUID{}
	for _, e := range all {
		if sees(e.Room) {
			out = append(out, Planned{Session: e, Near: e.near(now)})
			ids = append(ids, e.ID)
		}
	}
	checks, err := s.q(ctx).LatestChecks(ctx, ids)
	for _, c := range checks {
		for i := range out {
			if c.SessionID != nil && out[i].ID == *c.SessionID {
				out[i].Check = &Summary{c.CheckedAt, int(c.Ready), int(c.Total)}
			}
		}
	}
	return out, err
}

// NearRooms returns the rooms with an exam in less than 48 hours, or in progress.
func (s *Service) NearRooms(ctx context.Context) (map[uuid.UUID]bool, error) {
	now := s.clock.Now()
	all, err := s.sessions(ctx, now)
	out := map[uuid.UUID]bool{}
	for _, e := range all {
		if e.near(now) {
			out[e.Room] = true
		}
	}
	return out, err
}

// Check looks at every computer of a room, now, and keeps the result. It is
// linked to the next exam of this room when there is one soon.
func (s *Service) Check(ctx context.Context, v devices.Viewer, room uuid.UUID, by string) (Check, error) {
	sees, err := s.visible(ctx, v)
	if err != nil {
		return Check{}, err
	}
	if !sees(room) {
		return Check{}, ErrNotFound
	}
	computers, err := s.rooms.Situation(ctx, room)
	if err != nil {
		return Check{}, err
	}
	now := s.clock.Now()
	c := Check{Room: room, At: now, By: by, Total: len(computers)}
	c.Devices, c.Ready = evaluate(computers)
	if c.ID, err = uuid.NewV7(); err != nil {
		return Check{}, err
	}
	planned, err := s.sessions(ctx, now)
	if err != nil {
		return Check{}, err
	}
	for _, e := range planned { // the nearest comes first
		if e.Room == room && e.near(now) {
			c.Session = &e.ID
			break
		}
	}
	data, err := json.Marshal(c.Devices)
	if err != nil {
		return Check{}, err
	}
	return c, s.db.InTx(ctx, func(ctx context.Context) error {
		err := s.q(ctx).InsertCheck(ctx, examdb.InsertCheckParams{
			ID: c.ID, RoomID: room, SessionID: c.Session, CheckedAt: now, CheckedBy: by,
			Ready: int32(c.Ready), Total: int32(c.Total), Devices: data, //nolint:gosec // a room is small.
		})
		if err != nil {
			return err
		}
		return s.outbox.Publish(ctx, EventChanged, map[string]any{"room": room})
	})
}

// Checks returns the latest checks of a room, the newest first.
func (s *Service) Checks(ctx context.Context, v devices.Viewer, room uuid.UUID) ([]Check, error) {
	sees, err := s.visible(ctx, v)
	if err != nil {
		return nil, err
	}
	if !sees(room) {
		return nil, ErrNotFound
	}
	rows, err := s.q(ctx).RoomChecks(ctx, room)
	out := make([]Check, len(rows))
	for i, r := range rows {
		out[i] = Check{ID: r.ID, Room: r.RoomID, Session: r.SessionID, At: r.CheckedAt, By: r.CheckedBy, Ready: int(r.Ready), Total: int(r.Total)}
		if err := json.Unmarshal(r.Devices, &out[i].Devices); err != nil {
			return nil, err
		}
	}
	return out, err
}
