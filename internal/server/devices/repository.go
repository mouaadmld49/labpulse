package devices

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"labpulse/internal/server/devices/devicesdb"
	"labpulse/internal/server/platform"
)

type repository struct{ db *platform.DB }

func (r repository) q(ctx context.Context) *devicesdb.Queries { return devicesdb.New(r.db.Conn(ctx)) }

func (r repository) insertRoom(ctx context.Context, room Room, now time.Time) error {
	siteID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	site, err := r.q(ctx).EnsureSite(ctx, devicesdb.EnsureSiteParams{ID: siteID, Name: "Établissement", CreatedAt: now})
	if err != nil {
		return err
	}
	err = r.q(ctx).InsertRoom(ctx, devicesdb.InsertRoomParams{
		ID: room.ID, SiteID: site, Code: room.Code, Name: room.Name,
		PlanColumns: int16(room.Columns), PlanRows: int16(room.Rows), CreatedAt: now, //nolint:gosec // checked: at most 20.
	})
	if platform.IsUniqueViolation(err, "rooms_code_key") {
		return ErrRoomTaken
	}
	return err
}

func (r repository) insertToken(ctx context.Context, id uuid.UUID, hash []byte, uses int, now time.Time) error {
	return r.q(ctx).InsertToken(ctx, devicesdb.InsertTokenParams{
		ID: id, TokenHash: hash, MaxUses: int32(uses), //nolint:gosec // checked: at most 10000.
		CreatedAt: now, ExpiresAt: now.Add(TokenLifetime),
	})
}

func (r repository) useToken(ctx context.Context, hash []byte, now time.Time) (bool, error) {
	n, err := r.q(ctx).UseToken(ctx, devicesdb.UseTokenParams{TokenHash: hash, Now: now})
	return n == 1, err
}

func (r repository) roomIDByCode(ctx context.Context, code string) (*uuid.UUID, error) {
	id, err := r.q(ctx).RoomIDByCode(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // no such room yet: a normal case.
	}
	return &id, err
}

// insertDevice returns the short code, and whether the wanted code was free.
func (r repository) insertDevice(ctx context.Context, id uuid.UUID, code string, room *uuid.UUID, os string, now time.Time) (string, bool, error) {
	p := devicesdb.InsertDeviceParams{ID: id, Os: os, EnrolledAt: now, RoomID: room, QrCode: newQRCode()}
	if code != "" {
		p.Code = &code
	}
	for range 10 {
		p.ShortCode = newShortCode()
		n, err := r.q(ctx).InsertDevice(ctx, p)
		if err != nil {
			return "", false, err
		}
		if n == 1 {
			return p.ShortCode, p.Code != nil || code == "", nil
		}
		if p.Code != nil {
			taken, err := r.q(ctx).CodeTaken(ctx, p.Code)
			if err != nil {
				return "", false, err
			}
			if taken {
				p.Code, p.RoomID = nil, nil
			}
		}
	}
	return "", false, errors.New("no free short code")
}

func (r repository) insertCredential(ctx context.Context, id, device uuid.UUID, hash []byte, now time.Time) error {
	return r.q(ctx).InsertCredential(ctx, devicesdb.InsertCredentialParams{ID: id, DeviceID: device, SecretHash: hash, CreatedAt: now})
}

func (r repository) deviceBySecret(ctx context.Context, hash []byte) (uuid.UUID, error) {
	id, err := r.q(ctx).DeviceBySecret(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, ErrUnauthorized
	}
	return id, err
}

func (r repository) revoke(ctx context.Context, code string, now time.Time) (int64, error) {
	return r.q(ctx).RevokeCredentials(ctx, devicesdb.RevokeCredentialsParams{Code: &code, RevokedAt: &now})
}

// savePresence writes several heartbeats at once. Losing the last fraction of a
// second in a power cut is harmless here, so it does not wait for the disk.
func (r repository) savePresence(ctx context.Context, rows []devicesdb.UpsertPresenceParams) error {
	return r.db.InTx(ctx, func(ctx context.Context) error {
		if _, err := r.db.Conn(ctx).Exec(ctx, `SET LOCAL synchronous_commit = off`); err != nil {
			return err
		}
		return platform.ExecBatch(r.q(ctx).UpsertPresence(ctx, rows).Exec)
	})
}

func (r repository) goodbye(ctx context.Context, device, instance uuid.UUID, reason string, now time.Time) error {
	return r.q(ctx).SayGoodbye(ctx, devicesdb.SayGoodbyeParams{DeviceID: device, InstanceID: instance, GoodbyeAt: &now, GoodbyeReason: &reason})
}

func (r repository) saveInventory(ctx context.Context, device uuid.UUID, components, hash []byte, now time.Time) error {
	n, err := r.q(ctx).ConfirmInventory(ctx, devicesdb.ConfirmInventoryParams{DeviceID: device, ContentHash: hash, LastReceivedAt: now})
	if err != nil || n == 1 {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err := r.q(ctx).FirstBaseline(ctx, devicesdb.FirstBaselineParams{DeviceID: device, Components: components, SetAt: now}); err != nil {
		return err
	}
	return r.q(ctx).InsertInventory(ctx, devicesdb.InsertInventoryParams{
		ID: id, DeviceID: device, Components: components, ContentHash: hash, FirstReceivedAt: now,
	})
}

// list reads every computer, or only one. State is left to the service.
func (r repository) list(ctx context.Context, only *uuid.UUID) ([]Device, []bool, error) {
	rows, err := r.q(ctx).ListDevices(ctx, only)
	out, goodbye := make([]Device, len(rows)), make([]bool, len(rows))
	for i, d := range rows {
		out[i] = Device{
			ID: d.ID, Code: deref(d.Code), ShortCode: d.ShortCode, OS: d.Os, AgentVersion: deref(d.AgentVersion),
			LastSeenAt: d.LastSeenAt, CPU: d.Cpu, RAM: d.Ram, Temperature: d.Temperature,
			ClockOffset:    time.Duration(d.ClockOffsetMs.Int64) * time.Millisecond,
			DuplicateSince: d.DuplicateSince, GoodbyeReason: deref(d.GoodbyeReason),
			EnrolledAt: d.EnrolledAt, Room: d.RoomID, Seat: toSeat(d.SeatX, d.SeatY), Maintenance: d.MaintenanceSince != nil,
		}
		if d.PurchaseYear != nil {
			year := int(*d.PurchaseYear)
			out[i].PurchaseYear = &year
		}
		goodbye[i] = d.GoodbyeReason != nil
	}
	return out, goodbye, err
}

func toSeat(x, y *int16) *Seat {
	if x == nil || y == nil {
		return nil
	}
	return &Seat{int(*x), int(*y)}
}

func fromSeat(s *Seat) (x, y *int16) {
	if s == nil {
		return nil, nil
	}
	a, b := int16(s.X), int16(s.Y) //nolint:gosec // checked: below 20.
	return &a, &b
}

func (r repository) lastContact(ctx context.Context) (time.Time, error) {
	t, err := r.q(ctx).LastContact(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return t, err
}

func (r repository) rooms(ctx context.Context) ([]Room, error) {
	rows, err := r.q(ctx).ListRooms(ctx)
	out := make([]Room, len(rows))
	for i, m := range rows {
		out[i] = Room{ID: m.ID, Code: m.Code, Name: m.Name, Columns: int(m.PlanColumns), Rows: int(m.PlanRows)}
		if err := json.Unmarshal(m.OpeningHours, &out[i].Hours); err != nil {
			return nil, err
		}
	}
	return out, err
}

// lockRoom reads a room and blocks other changes of its plan.
func (r repository) lockRoom(ctx context.Context, id uuid.UUID) (Room, error) {
	m, err := r.q(ctx).GetRoomForUpdate(ctx, id)
	return Room{ID: m.ID, Code: m.Code, Name: m.Name, Columns: int(m.PlanColumns), Rows: int(m.PlanRows)}, notFound(err)
}

func (r repository) updateRoom(ctx context.Context, m Room) error {
	return r.q(ctx).UpdateRoom(ctx, devicesdb.UpdateRoomParams{
		ID: m.ID, Name: m.Name, PlanColumns: int16(m.Columns), PlanRows: int16(m.Rows), //nolint:gosec // checked: at most 20.
	})
}

func (r repository) deleteEmptyRoom(ctx context.Context, id uuid.UUID) (bool, error) {
	n, err := r.q(ctx).DeleteEmptyRoom(ctx, id)
	return n == 1, err
}

// seats returns the computers of a room, in the order of their codes.
func (r repository) seats(ctx context.Context, room uuid.UUID) ([]Placement, error) {
	rows, err := r.q(ctx).RoomDevices(ctx, &room)
	out := make([]Placement, len(rows))
	for i, d := range rows {
		out[i] = Placement{d.ID, toSeat(d.SeatX, d.SeatY)}
	}
	return out, err
}

func (r repository) clearSeats(ctx context.Context, room uuid.UUID) error {
	return r.q(ctx).ClearSeats(ctx, &room)
}

func (r repository) setSeat(ctx context.Context, room uuid.UUID, p Placement) error {
	x, y := fromSeat(p.Seat)
	return r.q(ctx).SetSeat(ctx, devicesdb.SetSeatParams{ID: p.Device, RoomID: &room, SeatX: x, SeatY: y})
}

func (r repository) adopt(ctx context.Context, room Room) error {
	return r.q(ctx).AdoptDevices(ctx, devicesdb.AdoptDevicesParams{RoomID: &room.ID, RoomCode: room.Code})
}

type lockedDevice struct {
	code, shortCode string
	room            *uuid.UUID
}

// lockDevice reads a computer that is still in use.
func (r repository) lockDevice(ctx context.Context, id uuid.UUID) (lockedDevice, error) {
	d, err := r.q(ctx).GetDeviceForUpdate(ctx, id)
	if err == nil && d.RetiredAt != nil {
		err = ErrNotFound
	}
	return lockedDevice{deref(d.Code), d.ShortCode, d.RoomID}, notFound(err)
}

// lockByCode returns the owner of a code, or nil.
func (r repository) lockByCode(ctx context.Context, code string) (*uuid.UUID, error) {
	id, err := r.q(ctx).DeviceByCodeForUpdate(ctx, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // a free code: a normal case.
	}
	return &id, err
}

func (r repository) place(ctx context.Context, id uuid.UUID, code string, room *uuid.UUID, seat *Seat) error {
	p := devicesdb.PlaceDeviceParams{ID: id, RoomID: room}
	if code != "" {
		p.Code = &code
	}
	p.SeatX, p.SeatY = fromSeat(seat)
	err := r.q(ctx).PlaceDevice(ctx, p)
	if platform.IsUniqueViolation(err, "devices_code_key") {
		return ErrCodeTaken
	}
	return err
}

func (r repository) setMaintenance(ctx context.Context, id uuid.UUID, since *time.Time) error {
	return r.q(ctx).SetMaintenance(ctx, devicesdb.SetMaintenanceParams{ID: id, MaintenanceSince: since})
}

func (r repository) retire(ctx context.Context, id uuid.UUID, now time.Time) error {
	if err := r.q(ctx).RetireDevice(ctx, devicesdb.RetireDeviceParams{ID: id, RetiredAt: &now}); err != nil {
		return err
	}
	return r.q(ctx).RevokeDevice(ctx, devicesdb.RevokeDeviceParams{DeviceID: id, RevokedAt: &now})
}

func (r repository) clearDuplicate(ctx context.Context, id uuid.UUID) error {
	return r.q(ctx).ClearDuplicate(ctx, id)
}

func (r repository) userRooms(ctx context.Context, user uuid.UUID) ([]uuid.UUID, error) {
	return r.q(ctx).UserRooms(ctx, user)
}

func (r repository) setUserRooms(ctx context.Context, user uuid.UUID, rooms []uuid.UUID) error {
	if err := r.q(ctx).DeleteUserRooms(ctx, user); err != nil {
		return err
	}
	for _, room := range rooms {
		err := r.q(ctx).InsertUserRoom(ctx, devicesdb.InsertUserRoomParams{UserID: user, RoomID: room})
		if platform.IsForeignKeyViolation(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r repository) latestInventory(ctx context.Context, id uuid.UUID) ([]byte, *time.Time, error) {
	row, err := r.q(ctx).LatestInventory(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	return row.Components, &row.LastReceivedAt, err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func newIDs(n int) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, n)
	for i := range ids {
		var err error
		if ids[i], err = uuid.NewV7(); err != nil {
			return nil, err
		}
	}
	return ids, nil
}
