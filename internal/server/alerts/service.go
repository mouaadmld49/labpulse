package alerts

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/server/alerts/alertsdb"
	"labpulse/internal/server/audit"
	"labpulse/internal/server/devices"
	"labpulse/internal/server/platform"
)

// AuditLog records administration actions.
type AuditLog interface {
	Record(ctx context.Context, e audit.Entry) error
}

// Service holds the alert rules.
type Service struct {
	db       *platform.DB
	repo     repository
	fleet    Fleet
	measures Measures
	outbox   *platform.Outbox
	audit    AuditLog
	clock    platform.Clock
}

// NewService builds the service.
func NewService(db *platform.DB, fleet Fleet, measures Measures, outbox *platform.Outbox, log AuditLog, clock platform.Clock) *Service {
	return &Service{db: db, repo: repository{db}, fleet: fleet, measures: measures, outbox: outbox, audit: log, clock: clock}
}

type event struct {
	Alert    *uuid.UUID `json:"alert,omitempty"`
	Incident *uuid.UUID `json:"incident,omitempty"`
	Rule     Rule       `json:"rule,omitempty"`
	Device   *uuid.UUID `json:"device,omitempty"`
	Room     *uuid.UUID `json:"room,omitempty"`
}

// AlertedDevices implements devices.AlertSource. A missing computer already has
// its own state.
func (s *Service) AlertedDevices(ctx context.Context) (map[uuid.UUID]bool, error) {
	list, err := s.repo.open(ctx)
	out := map[uuid.UUID]bool{}
	for _, a := range list {
		if a.Rule != Unreachable {
			out[a.Device] = true
		}
	}
	return out, err
}

func (r repository) setRecovering(ctx context.Context, id uuid.UUID, at *time.Time) error {
	return r.q(ctx).SetRecovering(ctx, alertsdb.SetRecoveringParams{ID: id, RecoveringAt: at})
}

func (r repository) addToIncident(ctx context.Context, id, device uuid.UUID) error {
	return r.q(ctx).AddIncidentDevice(ctx, alertsdb.AddIncidentDeviceParams{IncidentID: id, DeviceID: device})
}

func (s *Service) openIncident(ctx context.Context, room uuid.UUID, members []uuid.UUID) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		n, err := s.repo.q(ctx).InsertIncident(ctx, alertsdb.InsertIncidentParams{ID: id, RoomID: room, OpenedAt: s.clock.Now()})
		if err != nil || n == 0 {
			return err
		}
		for _, d := range members {
			if err := s.repo.addToIncident(ctx, id, d); err != nil {
				return err
			}
		}
		return s.outbox.Publish(ctx, EventOpened, event{Incident: &id, Room: &room})
	})
}

func (s *Service) joinIncident(ctx context.Context, n Incident, device uuid.UUID) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.addToIncident(ctx, n.ID, device); err != nil {
			return err
		}
		return s.outbox.Publish(ctx, "AlertChanged", event{Incident: &n.ID, Room: &n.Room})
	})
}

func (s *Service) resolveIncident(ctx context.Context, n Incident) error {
	now := s.clock.Now()
	return s.db.InTx(ctx, func(ctx context.Context) error {
		done, err := s.repo.q(ctx).ResolveIncident(ctx, alertsdb.ResolveIncidentParams{ID: n.ID, ResolvedAt: &now})
		if err != nil || done == 0 {
			return err
		}
		return s.outbox.Publish(ctx, EventResolved, event{Incident: &n.ID, Room: &n.Room})
	})
}

// List is what a person sees of the alerts.
type List struct {
	Incidents []Incident
	Alerts    []Alert
}

// Open returns what is happening in the rooms of v, the most serious first.
func (s *Service) Open(ctx context.Context, v devices.Viewer) (List, error) {
	rooms, all, err := s.fleet.VisibleRooms(ctx, v)
	if err != nil {
		return List{}, err
	}
	sees := func(room *uuid.UUID) bool { return all || room != nil && slices.Contains(rooms, *room) }
	incidents, err := s.repo.openIncidents(ctx)
	if err != nil {
		return List{}, err
	}
	alerts, err := s.repo.open(ctx)
	if err != nil {
		return List{}, err
	}
	out := List{[]Incident{}, []Alert{}}
	for _, n := range incidents {
		if sees(&n.Room) {
			out.Incidents = append(out.Incidents, n.Incident)
		}
	}
	for _, a := range alerts {
		if sees(a.Room) {
			out.Alerts = append(out.Alerts, a)
		}
	}
	return out, nil
}

// Cursor is the place of the last alert already read.
type Cursor struct {
	At time.Time
	ID uuid.UUID
}

// Past returns resolved alerts, the newest first, and the latest incidents with
// the first page.
func (s *Service) Past(ctx context.Context, v devices.Viewer, after *Cursor, limit int32) (List, error) {
	rooms, all, err := s.fleet.VisibleRooms(ctx, v)
	if err != nil {
		return List{}, err
	}
	out := List{Incidents: []Incident{}}
	p := alertsdb.PastAlertsParams{AllRooms: all, Rooms: append([]uuid.UUID{}, rooms...), BeforeAt: s.clock.Now().AddDate(1, 0, 0), BeforeID: uuid.Max, MaxRows: limit}
	if after != nil {
		p.BeforeAt, p.BeforeID = after.At, after.ID
	} else {
		incidents, err := s.repo.pastIncidents(ctx)
		if err != nil {
			return List{}, err
		}
		for _, n := range incidents {
			if all || slices.Contains(rooms, n.Room) {
				out.Incidents = append(out.Incidents, n)
			}
		}
	}
	out.Alerts, err = toAlerts(s.repo.q(ctx).PastAlerts(ctx, p))
	return out, err
}

// Acknowledge tells the others that somebody is dealing with an alert.
func (s *Service) Acknowledge(ctx context.Context, id uuid.UUID, incident bool, name string) error {
	now := s.clock.Now()
	return s.db.InTx(ctx, func(ctx context.Context) error {
		var n int64
		var err error
		e := event{Alert: &id}
		if incident {
			e = event{Incident: &id}
			n, err = s.repo.q(ctx).AcknowledgeIncident(ctx, alertsdb.AcknowledgeIncidentParams{ID: id, AcknowledgedAt: &now, AcknowledgedBy: &name})
		} else {
			n, err = s.repo.q(ctx).AcknowledgeAlert(ctx, alertsdb.AcknowledgeAlertParams{ID: id, AcknowledgedAt: &now, AcknowledgedBy: &name})
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.outbox.Publish(ctx, "AlertAcknowledged", e)
	})
}

// Health is the score of a computer and its latest alerts.
type Health struct {
	Score   int
	Reasons []Reason
	Alerts  []Alert
}

// Health computes 7.8 for one computer.
func (s *Service) Health(ctx context.Context, device uuid.UUID, purchaseYear *int, repairs int) (Health, error) {
	list, err := s.repo.ofDevice(ctx, device)
	if err != nil {
		return Health{}, err
	}
	var rules []Rule
	for _, a := range list {
		if a.ResolvedAt == nil {
			rules = append(rules, a.Rule)
		}
	}
	score, reasons := Score(rules, purchaseYear, repairs, s.clock.Now())
	return Health{score, reasons, list}, nil
}

// RoomSettings returns the thresholds of a room, in display order.
func (s *Service) RoomSettings(ctx context.Context, room uuid.UUID) ([]Setting, error) {
	custom, err := s.repo.settings(ctx)
	if err != nil {
		return nil, err
	}
	values, ok := custom[room]
	if !ok {
		values = defaultSettings()
	}
	out := make([]Setting, len(defaults))
	for i, d := range defaults {
		out[i] = values[d.Rule]
	}
	return out, nil
}

// SetRoomSettings replaces the thresholds of a room.
func (s *Service) SetRoomSettings(ctx context.Context, actor, room uuid.UUID, list []Setting) error {
	seen := map[Rule]bool{}
	for _, m := range list {
		if !m.valid() || seen[m.Rule] {
			return ErrInvalidSettings
		}
		seen[m.Rule] = true
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		for _, m := range list {
			if err := s.repo.saveSetting(ctx, room, m); err != nil {
				return err
			}
		}
		return s.audit.Record(ctx, audit.Entry{Actor: &actor, Action: "room.alert_rules_changed", TargetType: "room", TargetID: room.String()})
	})
}

// During returns the alerts opened between two dates.
func (s *Service) During(ctx context.Context, since, until time.Time) ([]Alert, error) {
	return toAlerts(s.repo.q(ctx).AlertsDuring(ctx, alertsdb.AlertsDuringParams{Since: since, Until: until}))
}

// IncidentsDuring returns the rooms of the incidents opened between two dates,
// once for each incident.
func (s *Service) IncidentsDuring(ctx context.Context, since, until time.Time) ([]uuid.UUID, error) {
	rows, err := s.repo.q(ctx).IncidentsDuring(ctx, alertsdb.IncidentsDuringParams{Since: since, Until: until})
	out := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		out[i] = r.RoomID
	}
	return out, err
}

// OpenRules returns the rules of the open alerts of each computer.
func (s *Service) OpenRules(ctx context.Context) (map[uuid.UUID][]Rule, error) {
	list, err := s.repo.open(ctx)
	out := map[uuid.UUID][]Rule{}
	for _, a := range list {
		out[a.Device] = append(out[a.Device], a.Rule)
	}
	return out, err
}

// HasCritical tells whether one of the rules is critical.
func HasCritical(rules []Rule) bool {
	return slices.ContainsFunc(rules, func(r Rule) bool { return r.severity() == Critical })
}

// Limit returns the opening threshold of a rule in a room.
func (s *Service) Limit(ctx context.Context, room uuid.UUID, rule Rule) (float64, error) {
	list, err := s.RoomSettings(ctx, room)
	if err != nil {
		return 0, err
	}
	for _, m := range list {
		if m.Rule == rule && m.OpenAt != nil {
			return *m.OpenAt, nil
		}
	}
	return 0, ErrNotFound
}
