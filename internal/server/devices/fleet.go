package devices

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/protocol"
	"labpulse/internal/server/devices/devicesdb"
)

// DayHours is one period of opening, such as 08:00 to 18:00.
type DayHours struct {
	Open  string `json:"open"`
	Close string `json:"close"`
}

// OpeningHours goes from Monday to Sunday; nil means closed.
type OpeningHours [7]*DayHours

const clockLayout = "15:04"

func (h OpeningHours) valid() bool {
	for _, d := range h {
		if d == nil {
			continue
		}
		from, err1 := time.Parse(clockLayout, d.Open)
		to, err2 := time.Parse(clockLayout, d.Close)
		if err1 != nil || err2 != nil || len(d.Open) != 5 || len(d.Close) != 5 || !from.Before(to) {
			return false
		}
	}
	return true
}

// OpenAt tells whether the room is open at a moment, in local time. A room that
// closes at 23:59 is open until midnight.
func (h OpeningHours) OpenAt(at time.Time, location *time.Location) bool {
	local := at.In(location)
	day := h[(int(local.Weekday())+6)%7] // Go starts on Sunday
	if day == nil {
		return false
	}
	// Same width: the order of the texts is the order of time.
	now := local.Format(clockLayout)
	return day.Open <= now && (now < day.Close || day.Close == "23:59")
}

// Computer is what the alert engine needs to know about a computer.
type Computer struct {
	Device
	Label   string
	Online  bool
	Missing bool
	// LostAt is when a missing computer was declared so.
	LostAt time.Time
	// Unexpected is false when nobody was there to notice: room closed, or
	// server stopped. Such a silence is shown but gives no alert.
	Unexpected bool
}

// Fleet returns every computer in use.
func (s *Service) Fleet(ctx context.Context) ([]Computer, error) {
	devices, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	rooms, err := s.repo.rooms(ctx)
	if err != nil {
		return nil, err
	}
	hours := make(map[uuid.UUID]OpeningHours, len(rooms))
	for _, r := range rooms {
		hours[r.ID] = r.Hours
	}
	out := make([]Computer, len(devices))
	for i, d := range devices {
		c := Computer{Device: d, Label: d.Code, Online: d.connection == StateOnline, Missing: d.connection == StateUnreachable && d.LastSeenAt != nil}
		if c.Label == "" {
			c.Label = d.ShortCode
		}
		if c.Missing {
			c.LostAt = d.LastSeenAt.Add(silence)
			c.Unexpected = d.Room != nil && hours[*d.Room].OpenAt(*d.LastSeenAt, s.location) && !s.lostWhileStopped(*d.LastSeenAt)
		}
		out[i] = c
	}
	return out, nil
}

// lostWhileStopped tells that a computer was still talking when the server was
// stopped: it may have been switched off normally since then.
func (s *Service) lostWhileStopped(seen time.Time) bool {
	return seen.Before(s.started) && s.lastListened.Sub(seen) < silence
}

// VisibleRooms returns the rooms that v may see, or all = true.
func (s *Service) VisibleRooms(ctx context.Context, v Viewer) (rooms []uuid.UUID, all bool, err error) {
	if v.AllRooms {
		return nil, true, nil
	}
	rooms, err = s.repo.userRooms(ctx, v.ID)
	return rooms, false, err
}

// HardwareChange is a difference with the hardware considered normal.
type HardwareChange struct {
	// Confirmed by a second identical inventory.
	Confirmed      bool
	Removed, Added []protocol.Component
}

// HardwareChanges is 7.6: it compares the latest inventories with the references.
func (s *Service) HardwareChanges(ctx context.Context) (map[uuid.UUID]HardwareChange, error) {
	rows, err := s.repo.q(ctx).ChangedHardware(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]HardwareChange{}
	for _, r := range rows {
		var before, after []protocol.Component
		if err := json.Unmarshal(r.Reference, &before); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(r.Latest, &after); err != nil {
			return nil, err
		}
		if removed, added := compareHardware(before, after); len(removed)+len(added) > 0 {
			out[r.DeviceID] = HardwareChange{r.Confirmed, removed, added}
		}
	}
	return out, nil
}

// compareHardware ignores the order. Two identical memory modules count as two.
func compareHardware(before, after []protocol.Component) (removed, added []protocol.Component) {
	count := map[string]int{}
	for _, c := range after {
		count[c.Fingerprint]++
	}
	for _, c := range before {
		if count[c.Fingerprint] > 0 {
			count[c.Fingerprint]--
		} else {
			removed = append(removed, c)
		}
	}
	for _, c := range after {
		if count[c.Fingerprint] > 0 {
			count[c.Fingerprint]--
			added = append(added, c)
		}
	}
	return removed, added
}

// AcceptHardware makes the latest inventory the new reference.
func (s *Service) AcceptHardware(ctx context.Context, actor, id uuid.UUID) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		n, err := s.repo.q(ctx).AcceptHardware(ctx, devicesdb.AcceptHardwareParams{DeviceID: id, SetAt: s.clock.Now()})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, &actor, "device.hardware_accepted", "device", id, nil)
	})
}

// SetPurchaseYear records the age of a computer; nil means unknown.
func (s *Service) SetPurchaseYear(ctx context.Context, actor, id uuid.UUID, year *int) error {
	p := devicesdb.SetPurchaseYearParams{ID: id}
	if year != nil {
		if *year < 1990 || *year > s.clock.Now().Year() {
			return ErrInvalidYear
		}
		y := int16(*year) //nolint:gosec // checked just above.
		p.PurchaseYear = &y
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.repo.lockDevice(ctx, id); err != nil {
			return err
		}
		if err := s.repo.q(ctx).SetPurchaseYear(ctx, p); err != nil {
			return err
		}
		return s.record(ctx, &actor, "device.purchase_year", "device", id, map[string]any{"year": year})
	})
}

// OpeningHours returns the hours of a room.
func (s *Service) OpeningHours(ctx context.Context, room uuid.UUID) (OpeningHours, error) {
	rooms, err := s.repo.rooms(ctx)
	if err != nil {
		return OpeningHours{}, err
	}
	for _, r := range rooms {
		if r.ID == room {
			return r.Hours, nil
		}
	}
	return OpeningHours{}, ErrNotFound
}

// SetOpeningHours changes the hours of a room.
func (s *Service) SetOpeningHours(ctx context.Context, actor, room uuid.UUID, h OpeningHours) error {
	if !h.valid() {
		return ErrInvalidHours
	}
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		n, err := s.repo.q(ctx).SetOpeningHours(ctx, devicesdb.SetOpeningHoursParams{ID: room, OpeningHours: data})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, &actor, "room.hours_changed", "room", room, map[string]any{"days": h})
	})
}

// Rooms returns every room.
func (s *Service) Rooms(ctx context.Context) ([]Room, error) { return s.repo.rooms(ctx) }

// Inventories returns the latest hardware of every computer.
func (s *Service) Inventories(ctx context.Context) (map[uuid.UUID][]protocol.Component, error) {
	rows, err := s.repo.q(ctx).LatestInventories(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]protocol.Component{}
	for _, r := range rows {
		var parts []protocol.Component
		if err := json.Unmarshal(r.Components, &parts); err != nil {
			return nil, err
		}
		out[r.DeviceID] = parts
	}
	return out, nil
}
