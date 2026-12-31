package devices

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/protocol"
)

// Address is how agents reach the server.
type Address struct {
	PublicURL string
	// CAURL is where Caddy gives its own authority; empty for a public certificate.
	CAURL string
	// QRURL is the address printed in the QR codes, reachable by phones.
	QRURL string
}

// EnrollmentKey makes the text that an administrator copies to the computers.
func (s *Service) EnrollmentKey(ctx context.Context, actor *uuid.UUID, a Address, uses int) (string, error) {
	var key protocol.EnrollmentKey
	var err error
	if a.CAURL != "" {
		if key.CAFingerprint, err = caFingerprint(ctx, a.CAURL); err != nil {
			return "", fmt.Errorf("certificate authority: %w", err)
		}
	}
	if key.Token, err = s.CreateToken(ctx, actor, uses); err != nil {
		return "", err
	}
	return key.String(), nil
}

// caFingerprint reads the authority over the private container network. Its
// SHA-256 then travels in the enrolment key, which the technician carries.
func caFingerprint(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode(body)
	if res.StatusCode != http.StatusOK || block == nil {
		return "", errors.New("no certificate at " + url)
	}
	sum := sha256.Sum256(block.Bytes)
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}
