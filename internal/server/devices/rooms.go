package devices

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/protocol"
	"labpulse/internal/server/audit"
)

// Placement puts a computer on a seat, or beside the plan when Seat is nil.
type Placement struct {
	Device uuid.UUID
	Seat   *Seat
}

// AddRoom creates a room, and puts in it the computers already installed with a
// code of this room.
func (s *Service) AddRoom(ctx context.Context, actor *uuid.UUID, room Room) (Room, error) {
	room.Code, room.Name = strings.ToUpper(strings.TrimSpace(room.Code)), strings.TrimSpace(room.Name)
	if !roomPattern.MatchString(room.Code) || !validText(room.Name, 1, 100) || !validPlan(room.Columns, room.Rows) {
		return Room{}, ErrInvalidRoom
	}
	var err error
	if room.ID, err = uuid.NewV7(); err != nil {
		return Room{}, err
	}
	return room, s.db.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.insertRoom(ctx, room, s.clock.Now()); err != nil {
			return err
		}
		if err := s.repo.adopt(ctx, room); err != nil {
			return err
		}
		if err := s.seatEveryone(ctx, room.ID); err != nil {
			return err
		}
		return s.record(ctx, actor, "room.created", "room", room.ID, map[string]any{"code": room.Code})
	})
}

// seatEveryone gives a free seat to each computer of the room that has none.
func (s *Service) seatEveryone(ctx context.Context, id uuid.UUID) error {
	room, err := s.repo.lockRoom(ctx, id)
	if err != nil {
		return err
	}
	placed, err := s.repo.seats(ctx, id)
	if err != nil {
		return err
	}
	taken := map[Seat]bool{}
	for _, p := range placed {
		if p.Seat != nil {
			taken[*p.Seat] = true
		}
	}
	for _, p := range placed {
		if p.Seat != nil {
			continue
		}
		if p.Seat = freeSeat(room.Columns, room.Rows, taken); p.Seat == nil {
			return nil // full: the others are listed beside the plan
		}
		taken[*p.Seat] = true
		if err := s.repo.setSeat(ctx, id, p); err != nil {
			return err
		}
	}
	return nil
}

// ChangeRoom changes the name and the plan of a room in one step. seats must name
// every computer to put on the plan; the others go beside it.
func (s *Service) ChangeRoom(ctx context.Context, actor uuid.UUID, room Room, seats []Placement) error {
	room.Name = strings.TrimSpace(room.Name)
	if !validText(room.Name, 1, 100) || !validPlan(room.Columns, room.Rows) {
		return ErrInvalidRoom
	}
	devices, taken := map[uuid.UUID]bool{}, map[Seat]bool{}
	for _, p := range seats {
		if p.Seat == nil || p.Seat.X < 0 || p.Seat.X >= room.Columns || p.Seat.Y < 0 || p.Seat.Y >= room.Rows ||
			taken[*p.Seat] || devices[p.Device] {
			return ErrInvalidLayout
		}
		taken[*p.Seat], devices[p.Device] = true, true
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.repo.lockRoom(ctx, room.ID); err != nil {
			return err
		}
		if err := s.repo.updateRoom(ctx, room); err != nil {
			return err
		}
		if err := s.repo.clearSeats(ctx, room.ID); err != nil {
			return err
		}
		for _, p := range seats {
			// A computer moved to another room in the meantime is ignored.
			if err := s.repo.setSeat(ctx, room.ID, p); err != nil {
				return err
			}
		}
		return s.record(ctx, &actor, "room.updated", "room", room.ID, nil)
	})
}

// DeleteRoom removes a room without computers.
func (s *Service) DeleteRoom(ctx context.Context, actor, id uuid.UUID) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		room, err := s.repo.lockRoom(ctx, id)
		if err != nil {
			return err
		}
		ok, err := s.repo.deleteEmptyRoom(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrRoomNotEmpty
		}
		return s.record(ctx, &actor, "room.deleted", "room", id, map[string]any{"code": room.Code})
	})
}

// PlaceDevice gives a code to a computer; the code chooses the room. When another
// computer has this code, replace tells to retire it: this is what happens when a
// computer is replaced or installed again.
func (s *Service) PlaceDevice(ctx context.Context, actor, id uuid.UUID, wanted string, replace bool) error {
	code, roomCode, err := parseCode(wanted)
	if err != nil || code == "" {
		return ErrInvalidCode
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		room, err := s.repo.roomIDByCode(ctx, roomCode)
		if err != nil {
			return err
		}
		if room == nil {
			return ErrNoSuchRoom
		}
		// Also serialises the choice of seats.
		if _, err := s.repo.lockRoom(ctx, *room); err != nil {
			return err
		}
		device, err := s.repo.lockDevice(ctx, id)
		if err != nil {
			return err
		}
		var seat *Seat
		placed, err := s.repo.seats(ctx, *room)
		if err != nil {
			return err
		}
		owner, err := s.repo.lockByCode(ctx, code)
		if err != nil {
			return err
		}
		if owner != nil && *owner != id {
			if !replace {
				return ErrCodeTaken
			}
			if err := s.retire(ctx, actor, *owner, code); err != nil {
				return err
			}
			if err := s.moveQRCode(ctx, *owner, id); err != nil {
				return err
			}
		}
		from := id // keep its own seat, or take the one of the computer it replaces
		if owner != nil {
			from = *owner
		}
		for _, p := range placed {
			if p.Device == from {
				seat = p.Seat
			}
		}
		if err := s.repo.place(ctx, id, code, room, seat); err != nil {
			return err
		}
		if err := s.seatEveryone(ctx, *room); err != nil {
			return err
		}
		return s.record(ctx, &actor, "device.placed", "device", id, map[string]any{"code": code, "former_code": device.code})
	})
}

// RetireDevice removes a computer from the rooms and refuses its agent. Its
// history stays in the database.
func (s *Service) RetireDevice(ctx context.Context, actor, id uuid.UUID) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		device, err := s.repo.lockDevice(ctx, id)
		if err != nil {
			return err
		}
		return s.retire(ctx, actor, id, device.code)
	})
}

func (s *Service) retire(ctx context.Context, actor, id uuid.UUID, code string) error {
	if err := s.repo.retire(ctx, id, s.clock.Now()); err != nil {
		return err
	}
	return s.record(ctx, &actor, "device.retired", "device", id, map[string]any{"former_code": code})
}

// SetMaintenance marks a computer as being repaired, or as back in service.
func (s *Service) SetMaintenance(ctx context.Context, actor, id uuid.UUID, on bool) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.repo.lockDevice(ctx, id); err != nil {
			return err
		}
		var since *time.Time
		if on {
			now := s.clock.Now()
			since = &now
		}
		if err := s.repo.setMaintenance(ctx, id, since); err != nil {
			return err
		}
		return s.record(ctx, &actor, "device.maintenance", "device", id, map[string]any{"on": on})
	})
}

// ForgetDuplicate removes the warning about two computers with one identity, once
// the copy has been installed again.
func (s *Service) ForgetDuplicate(ctx context.Context, actor, id uuid.UUID) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.clearDuplicate(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, &actor, "device.duplicate_cleared", "device", id, nil)
	})
}

// UserRooms returns the rooms given to a technician.
func (s *Service) UserRooms(ctx context.Context, user uuid.UUID) ([]uuid.UUID, error) {
	return s.repo.userRooms(ctx, user)
}

// SetUserRooms replaces the rooms given to a technician.
func (s *Service) SetUserRooms(ctx context.Context, actor, user uuid.UUID, rooms []uuid.UUID) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.setUserRooms(ctx, user, rooms); err != nil {
			return err
		}
		return s.record(ctx, &actor, "user.rooms_changed", "user", user, map[string]any{"rooms": rooms})
	})
}

// visible returns the test that decides which rooms a person sees. A computer
// without a room is shown only to those who see everything.
func (s *Service) visible(ctx context.Context, v Viewer) (func(*uuid.UUID) bool, error) {
	if v.AllRooms {
		return func(*uuid.UUID) bool { return true }, nil
	}
	ids, err := s.repo.userRooms(ctx, v.ID)
	allowed := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		allowed[id] = true
	}
	return func(room *uuid.UUID) bool { return room != nil && allowed[*room] }, err
}

// RoomDevices is a room with its computers.
type RoomDevices struct {
	Room
	Devices []Device
}

// Overview returns the rooms that v may see, with their computers.
func (s *Service) Overview(ctx context.Context, v Viewer) ([]RoomDevices, error) {
	sees, err := s.visible(ctx, v)
	if err != nil {
		return nil, err
	}
	rooms, err := s.repo.rooms(ctx)
	if err != nil {
		return nil, err
	}
	devices, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out, index := []RoomDevices{}, map[uuid.UUID]int{}
	for _, room := range rooms {
		if sees(&room.ID) {
			index[room.ID] = len(out)
			out = append(out, RoomDevices{Room: room, Devices: []Device{}})
		}
	}
	for _, d := range devices {
		if d.Room == nil {
			continue
		}
		if i, ok := index[*d.Room]; ok {
			out[i].Devices = append(out[i].Devices, d)
		}
	}
	return out, nil
}

// Unplaced returns the computers waiting for a place.
func (s *Service) Unplaced(ctx context.Context) ([]Device, error) {
	devices, err := s.List(ctx)
	out := []Device{}
	for _, d := range devices {
		if d.Room == nil {
			out = append(out, d)
		}
	}
	return out, err
}

// Inventory is the latest hardware list of a computer.
type Inventory struct {
	Components []protocol.Component
	ReceivedAt *time.Time
}

// Device returns one computer, if v may see it.
func (s *Service) Device(ctx context.Context, v Viewer, id uuid.UUID) (Device, Inventory, error) {
	list, err := s.list(ctx, &id)
	if err != nil {
		return Device{}, Inventory{}, err
	}
	sees, err := s.visible(ctx, v)
	if err != nil {
		return Device{}, Inventory{}, err
	}
	if len(list) == 0 || !sees(list[0].Room) {
		return Device{}, Inventory{}, ErrNotFound
	}
	inventory := Inventory{Components: []protocol.Component{}}
	raw, at, err := s.repo.latestInventory(ctx, id)
	if err != nil || at == nil {
		return list[0], inventory, err
	}
	inventory.ReceivedAt = at
	return list[0], inventory, json.Unmarshal(raw, &inventory.Components)
}

// Sees tells whether v may see a computer. Used by the other modules.
func (s *Service) Sees(ctx context.Context, v Viewer, id uuid.UUID) error {
	_, _, err := s.Device(ctx, v, id)
	return err
}

func (s *Service) record(ctx context.Context, actor *uuid.UUID, action, kind string, id uuid.UUID, details map[string]any) error {
	return s.audit.Record(ctx, audit.Entry{Actor: actor, Action: action, TargetType: kind, TargetID: id.String(), Details: details})
}
