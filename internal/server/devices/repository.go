package devices

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"labpulse/internal/server/devices/devicesdb"
	"labpulse/internal/server/platform"
)

type repository struct{ db *platform.DB }

func (r repository) q(ctx context.Context) *devicesdb.Queries { return devicesdb.New(r.db.Conn(ctx)) }

func (r repository) insertRoom(ctx context.Context, code, name string, now time.Time) error {
	ids, err := newIDs(2)
	if err != nil {
		return err
	}
	site, err := r.q(ctx).EnsureSite(ctx, devicesdb.EnsureSiteParams{ID: ids[0], Name: "Établissement", CreatedAt: now})
	if err != nil {
		return err
	}
	err = r.q(ctx).InsertRoom(ctx, devicesdb.InsertRoomParams{ID: ids[1], SiteID: site, Code: code, Name: name, CreatedAt: now})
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

// insertDevice returns the short code, and whether the wanted code was free.
func (r repository) insertDevice(ctx context.Context, id uuid.UUID, code, room, os string, now time.Time) (string, bool, error) {
	p := devicesdb.InsertDeviceParams{ID: id, Os: os, EnrolledAt: now}
	if code != "" {
		p.Code = &code
		roomID, err := r.q(ctx).RoomIDByCode(ctx, room)
		if err == nil {
			p.RoomID = &roomID
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return "", false, err
		}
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
	return r.q(ctx).InsertInventory(ctx, devicesdb.InsertInventoryParams{
		ID: id, DeviceID: device, Components: components, ContentHash: hash, FirstReceivedAt: now,
	})
}

func (r repository) list(ctx context.Context) ([]Device, error) {
	rows, err := r.q(ctx).ListDevices(ctx)
	out := make([]Device, len(rows))
	for i, d := range rows {
		out[i] = Device{
			ID: d.ID, Code: deref(d.Code), ShortCode: d.ShortCode, OS: d.Os, AgentVersion: deref(d.AgentVersion),
			LastSeenAt: d.LastSeenAt, CPU: d.Cpu, RAM: d.Ram, Temperature: d.Temperature,
			ClockOffset:    time.Duration(d.ClockOffsetMs.Int64) * time.Millisecond,
			DuplicateSince: d.DuplicateSince, GoodbyeReason: deref(d.GoodbyeReason),
		}
	}
	return out, err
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
