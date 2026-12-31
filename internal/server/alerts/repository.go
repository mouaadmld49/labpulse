package alerts

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/server/alerts/alertsdb"
	"labpulse/internal/server/platform"
)

type repository struct{ db *platform.DB }

func (r repository) q(ctx context.Context) *alertsdb.Queries { return alertsdb.New(r.db.Conn(ctx)) }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func toAlerts(rows []alertsdb.Alert, err error) ([]Alert, error) {
	if err != nil {
		return nil, err
	}
	out := make([]Alert, len(rows))
	for i, a := range rows {
		out[i] = Alert{
			ID: a.ID, Device: a.DeviceID, Rule: Rule(a.Rule), Severity: Severity(a.Severity), Label: a.Label, Room: a.RoomID,
			OpenedAt: a.OpenedAt, ResolvedAt: a.ResolvedAt, AcknowledgedAt: a.AcknowledgedAt, AcknowledgedBy: deref(a.AcknowledgedBy),
		}
		if err := json.Unmarshal(a.Details, &out[i].Details); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r repository) open(ctx context.Context) ([]Alert, error) {
	return toAlerts(r.q(ctx).OpenAlerts(ctx))
}

func (r repository) ofDevice(ctx context.Context, id uuid.UUID) ([]Alert, error) {
	return toAlerts(r.q(ctx).DeviceAlerts(ctx, id))
}

// insert returns false when the same alert is already open.
func (r repository) insert(ctx context.Context, a Alert) (bool, error) {
	details, err := json.Marshal(a.Details)
	if err != nil {
		return false, err
	}
	n, err := r.q(ctx).InsertAlert(ctx, alertsdb.InsertAlertParams{
		ID: a.ID, DeviceID: a.Device, Rule: string(a.Rule), Severity: string(a.Severity), Details: details,
		Label: a.Label, RoomID: a.Room, OpenedAt: a.OpenedAt,
	})
	return n == 1, err
}

func (r repository) setDetails(ctx context.Context, id uuid.UUID, d Details) error {
	details, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return r.q(ctx).SetDetails(ctx, alertsdb.SetDetailsParams{ID: id, Details: details})
}

func (r repository) resolve(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	n, err := r.q(ctx).ResolveAlert(ctx, alertsdb.ResolveAlertParams{ID: id, ResolvedAt: &now})
	return n == 1, err
}

func (r repository) openIncidents(ctx context.Context) ([]openIncident, error) {
	rows, err := r.q(ctx).OpenIncidents(ctx)
	out := make([]openIncident, len(rows))
	for i, n := range rows {
		out[i] = openIncident{members: n.Devices, Incident: Incident{
			ID: n.ID, Room: n.RoomID, OpenedAt: n.OpenedAt, AcknowledgedAt: n.AcknowledgedAt,
			AcknowledgedBy: deref(n.AcknowledgedBy), Devices: len(n.Devices), recoveringAt: n.RecoveringAt,
		}}
	}
	return out, err
}

func (r repository) pastIncidents(ctx context.Context) ([]Incident, error) {
	rows, err := r.q(ctx).PastIncidents(ctx)
	out := make([]Incident, len(rows))
	for i, n := range rows {
		out[i] = Incident{
			ID: n.ID, Room: n.RoomID, OpenedAt: n.OpenedAt, ResolvedAt: n.ResolvedAt, AcknowledgedAt: n.AcknowledgedAt,
			AcknowledgedBy: deref(n.AcknowledgedBy), Devices: int(n.Devices),
		}
	}
	return out, err
}

// settings returns the thresholds that differ from the default ones, by room.
func (r repository) settings(ctx context.Context) (map[uuid.UUID]Settings, error) {
	rows, err := r.q(ctx).ListRules(ctx)
	out := map[uuid.UUID]Settings{}
	wide := func(v *float32) *float64 {
		if v == nil {
			return nil
		}
		return number(float64(*v))
	}
	for _, m := range rows {
		s, ok := out[m.RoomID]
		if !ok {
			s = defaultSettings()
			out[m.RoomID] = s
		}
		setting := Setting{Rule: Rule(m.Rule), Enabled: m.Enabled, OpenAt: wide(m.OpenAt), CloseAt: wide(m.CloseAt)}
		if m.Minutes != nil {
			setting.Minutes = minutes(int(*m.Minutes))
		}
		s[setting.Rule] = setting
	}
	return out, err
}

func (r repository) saveSetting(ctx context.Context, room uuid.UUID, s Setting) error {
	p := alertsdb.UpsertRuleParams{RoomID: room, Rule: string(s.Rule), Enabled: s.Enabled, OpenAt: platform.Real(s.OpenAt), CloseAt: platform.Real(s.CloseAt)}
	if s.Minutes != nil {
		m := int16(*s.Minutes) //nolint:gosec // checked: at most 60.
		p.Minutes = &m
	}
	err := r.q(ctx).UpsertRule(ctx, p)
	if platform.IsForeignKeyViolation(err) {
		return ErrNotFound
	}
	return err
}
