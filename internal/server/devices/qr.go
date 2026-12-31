package devices

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"labpulse/internal/server/devices/devicesdb"
)

// newQRCode returns 80 random bits: nobody can guess the code of another computer.
func newQRCode() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.EncodeToString(b)) // 16 characters, no padding
}

// Target is a computer concerned by a ticket.
type Target struct {
	ID    uuid.UUID
	Label string
	Room  *uuid.UUID
}

// ByQR finds a computer from the code printed on it.
func (s *Service) ByQR(ctx context.Context, code string) (Target, error) {
	d, err := s.repo.q(ctx).DeviceByQR(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return Target{}, ErrNotFound
	}
	label := deref(d.Code)
	if label == "" {
		label = d.ShortCode
	}
	return Target{d.ID, label, d.RoomID}, err
}

// Target returns a computer that v may see.
func (s *Service) Target(ctx context.Context, v Viewer, id uuid.UUID) (Target, error) {
	d, _, err := s.Device(ctx, v, id)
	label := d.Code
	if label == "" {
		label = d.ShortCode
	}
	return Target{d.ID, label, d.Room}, err
}

// QRCode is what is printed for one computer.
type QRCode struct{ Label, Code string }

// QRCodes returns the codes of a room, in order.
func (s *Service) QRCodes(ctx context.Context, room uuid.UUID) ([]QRCode, error) {
	rows, err := s.repo.q(ctx).RoomQRCodes(ctx, &room)
	out := make([]QRCode, len(rows))
	for i, r := range rows {
		out[i] = QRCode{deref(r.Code), r.QrCode}
	}
	return out, err
}

// moveQRCode gives the label already stuck on the table to the new computer.
func (s *Service) moveQRCode(ctx context.Context, from, to uuid.UUID) error {
	code, err := s.repo.q(ctx).GetQRCode(ctx, from)
	if err != nil {
		return err
	}
	if err := s.repo.q(ctx).SetQRCode(ctx, devicesdb.SetQRCodeParams{ID: from, QrCode: newQRCode()}); err != nil {
		return err
	}
	return s.repo.q(ctx).SetQRCode(ctx, devicesdb.SetQRCodeParams{ID: to, QrCode: code})
}
