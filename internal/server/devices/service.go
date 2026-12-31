package devices

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/protocol"
	"labpulse/internal/server/audit"
	"labpulse/internal/server/devices/devicesdb"
	"labpulse/internal/server/platform"
)

// AuditLog records administration actions.
type AuditLog interface {
	Record(ctx context.Context, e audit.Entry) error
}

// Service holds the rules about computers.
type Service struct {
	db       *platform.DB
	repo     repository
	audit    AuditLog
	clock    platform.Clock
	presence *platform.Batcher[devicesdb.UpsertPresenceParams]
	live     *hub
	alerts   AlertSource
	location *time.Location
	updates  func() map[string]string

	// started and lastListened are used by decision D3: see connection.
	started, lastListened time.Time
}

// AlertSource tells which computers have an open alert. Implemented by the alerts
// module, which itself reads this one: hence SetAlertSource.
type AlertSource interface {
	AlertedDevices(ctx context.Context) (map[uuid.UUID]bool, error)
}

// SetUpdates tells which agent versions are offered, by system.
func (s *Service) SetUpdates(available func() map[string]string) { s.updates = available }

// System returns the operating system of a computer.
func (s *Service) System(ctx context.Context, id uuid.UUID) (string, error) {
	return s.repo.q(ctx).DeviceSystem(ctx, id)
}

// SetAlertSource must be called before Run.
func (s *Service) SetAlertSource(a AlertSource) { s.alerts = a }

// NewService builds the service. Run must be started to accept heartbeats.
// Opening hours are read in location.
func NewService(db *platform.DB, log AuditLog, clock platform.Clock, location *time.Location) *Service {
	s := &Service{location: location, updates: func() map[string]string { return nil }, db: db, repo: repository{db: db}, audit: log, clock: clock, live: newHub(), started: clock.Now()}
	s.presence = platform.NewBatcher(25*time.Millisecond, 500, s.repo.savePresence)
	return s
}

// Start remembers when the server last heard an agent, before new ones arrive.
func (s *Service) Start(ctx context.Context) (err error) {
	s.started = s.clock.Now()
	s.lastListened, err = s.repo.lastContact(ctx)
	return err
}

// Run writes heartbeats until ctx ends.
func (s *Service) Run(ctx context.Context) { s.presence.Run(ctx) }

// CreateToken returns an enrolment token, valid 24 hours for a number of computers.
func (s *Service) CreateToken(ctx context.Context, actor *uuid.UUID, uses int) (string, error) {
	if uses < 1 || uses > 10000 {
		return "", ErrInvalidUses
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	token := newSecret()
	return token, s.db.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.insertToken(ctx, id, hash(token), uses, s.clock.Now()); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Actor: actor, Action: "enrollment_token.created", TargetType: "enrollment_token", TargetID: id.String(),
			Details: map[string]any{"uses": uses},
		})
	})
}

// Enroll registers a computer and gives it its own secret. When the wanted code
// belongs to another computer, the new one waits for a place instead of failing.
func (s *Service) Enroll(ctx context.Context, in protocol.EnrollRequest) (protocol.EnrollResponse, error) {
	var out protocol.EnrollResponse
	code, room, err := parseCode(in.Code)
	if err != nil {
		return out, err
	}
	if in.OS != "windows" && in.OS != "linux" {
		return out, ErrInvalidMessage
	}
	ids, err := newIDs(2)
	if err != nil {
		return out, err
	}
	out.Secret = newSecret()
	err = s.db.InTx(ctx, func(ctx context.Context) error {
		now := s.clock.Now()
		ok, err := s.repo.useToken(ctx, hash(in.Token), now)
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalidToken
		}
		var roomID *uuid.UUID
		if room != "" {
			if roomID, err = s.repo.roomIDByCode(ctx, room); err != nil {
				return err
			}
		}
		if out.ShortCode, out.CodeAccepted, err = s.repo.insertDevice(ctx, ids[0], code, roomID, in.OS, now); err != nil {
			return err
		}
		if roomID != nil && out.CodeAccepted {
			if err := s.seatEveryone(ctx, *roomID); err != nil {
				return err
			}
		}
		if err := s.repo.insertCredential(ctx, ids[1], ids[0], hash(out.Secret), now); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Action: "device.enrolled", TargetType: "device", TargetID: ids[0].String(),
			Details: map[string]any{"short_code": out.ShortCode},
		})
	})
	if err != nil {
		return protocol.EnrollResponse{}, err
	}
	return out, nil
}

// Authenticate finds the computer behind an agent secret.
func (s *Service) Authenticate(ctx context.Context, secret string) (uuid.UUID, error) {
	return s.repo.deviceBySecret(ctx, hash(secret))
}

// Heartbeat records that a computer is on.
func (s *Service) Heartbeat(ctx context.Context, device uuid.UUID, h protocol.HeartbeatRequest) (protocol.HeartbeatResponse, error) {
	instance, err := uuid.Parse(h.InstanceID)
	if err != nil || !validHeartbeat(h) {
		return protocol.HeartbeatResponse{}, ErrInvalidMessage
	}
	now := s.clock.Now()
	err = s.presence.Submit(ctx, devicesdb.UpsertPresenceParams{
		DeviceID: device, LastSeenAt: now, AgentVersion: h.AgentVersion, InstanceID: instance,
		ClockOffsetMs: h.SentAt.Sub(now).Milliseconds(),
		Cpu:           platform.Real(h.CPU), Ram: platform.Real(h.RAM), Temperature: platform.Real(h.Temperature),
	})
	return protocol.HeartbeatResponse{ServerTime: s.clock.Now(), Config: protocol.DefaultConfig(), Updates: s.updates()}, err
}

// Goodbye records an expected silence.
func (s *Service) Goodbye(ctx context.Context, device uuid.UUID, g protocol.GoodbyeRequest) error {
	instance, err := uuid.Parse(g.InstanceID)
	if err != nil {
		return ErrInvalidMessage
	}
	switch g.Reason {
	case protocol.GoodbyeShutdown, protocol.GoodbyeSuspend, protocol.GoodbyeStop:
		return s.repo.goodbye(ctx, device, instance, g.Reason, s.clock.Now())
	default:
		return ErrInvalidMessage
	}
}

// SaveInventory keeps an inventory when it differs from the latest one.
func (s *Service) SaveInventory(ctx context.Context, device uuid.UUID, in protocol.InventoryRequest) error {
	if !validInventory(in) {
		return ErrInvalidMessage
	}
	components, err := json.Marshal(in.Components)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(components)
	return s.db.InTx(ctx, func(ctx context.Context) error {
		return s.repo.saveInventory(ctx, device, components, sum[:], s.clock.Now())
	})
}

// Revoke makes the secrets of a computer useless. code is S1-PC07 or a short code.
func (s *Service) Revoke(ctx context.Context, code string) error {
	code = strings.ToUpper(strings.TrimSpace(code))
	return s.db.InTx(ctx, func(ctx context.Context) error {
		n, err := s.repo.revoke(ctx, code, s.clock.Now())
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.audit.Record(ctx, audit.Entry{Action: "device.revoked", TargetType: "device", TargetID: code})
	})
}

// List returns every computer in use, with its state.
func (s *Service) List(ctx context.Context) ([]Device, error) { return s.list(ctx, nil) }

func (s *Service) list(ctx context.Context, only *uuid.UUID) ([]Device, error) {
	list, goodbye, err := s.repo.list(ctx, only)
	if err != nil {
		return nil, err
	}
	alerted, err := s.alerts.AlertedDevices(ctx)
	now := s.clock.Now()
	for i := range list {
		d := &list[i]
		d.connection = connection(now, s.started, s.lastListened, d.LastSeenAt, goodbye[i])
		d.State = shown(d.connection, d.Maintenance, alerted[d.ID])
	}
	return list, err
}

func newSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hash(secret string) []byte { h := sha256.Sum256([]byte(secret)); return h[:] }
