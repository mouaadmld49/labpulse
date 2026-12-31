// Package devices manages rooms, computers, their enrolment and their presence.
package devices

import (
	"crypto/rand"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"labpulse/internal/protocol"
)

// Domain errors.
var (
	ErrInvalidToken   = errors.New("enrolment token unknown, expired or used up")
	ErrInvalidCode    = errors.New("a device code looks like S1-PC07")
	ErrInvalidRoom    = errors.New("a room needs a code such as S1 and a name")
	ErrRoomTaken      = errors.New("room code already used")
	ErrInvalidUses    = errors.New("the number of uses must be 1 to 10000")
	ErrInvalidMessage = errors.New("invalid message")
	ErrUnauthorized   = errors.New("unknown or revoked agent")
	ErrNotFound       = errors.New("device not found")
)

// TokenLifetime is how long an enrolment token can be used.
const TokenLifetime = 24 * time.Hour

var (
	codePattern = regexp.MustCompile(`^[A-Z0-9]{1,10}-[A-Z0-9]{1,10}$`)
	roomPattern = regexp.MustCompile(`^[A-Z0-9]{1,10}$`)
)

// Device is a computer with its last known situation. Nil means unknown.
type Device struct {
	ID             uuid.UUID
	Code           string // empty while waiting for a place
	ShortCode      string
	OS             string
	AgentVersion   string
	LastSeenAt     *time.Time
	CPU            *float32
	RAM            *float32
	Temperature    *float32
	ClockOffset    time.Duration
	DuplicateSince *time.Time
	GoodbyeReason  string
}

// parseCode returns the device code and its room part. Empty means no code.
func parseCode(s string) (code, room string, err error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return "", "", nil
	}
	if !codePattern.MatchString(s) {
		return "", "", ErrInvalidCode
	}
	room, _, _ = strings.Cut(s, "-")
	return s, room, nil
}

// shortCodeAlphabet has no character that looks like another one.
const shortCodeAlphabet = "ACDEFGHJKLMNPQRTUVWXY3479"

func newShortCode() string {
	b := make([]byte, 0, 5)
	buf := make([]byte, 1)
	for len(b) < 5 {
		_, _ = rand.Read(buf)
		// 250 is a multiple of 25: every character is equally likely.
		if buf[0] < 250 {
			b = append(b, shortCodeAlphabet[int(buf[0])%len(shortCodeAlphabet)])
		}
	}
	return string(b)
}

func validText(s string, low, high int) bool {
	n := utf8.RuneCountInString(s)
	return utf8.ValidString(s) && n >= low && n <= high && !strings.ContainsRune(s, 0)
}

func inRange(v *float64, low, high float64) bool { return v == nil || (*v >= low && *v <= high) }

func validHeartbeat(h protocol.HeartbeatRequest) bool {
	return validText(h.AgentVersion, 1, 50) && !h.SentAt.IsZero() &&
		inRange(h.CPU, 0, 100) && inRange(h.RAM, 0, 100) && inRange(h.Temperature, -40, 150)
}

var (
	fingerprintPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	componentKinds     = map[string]bool{"cpu": true, "board": true, "memory": true, "disk": true, "gpu": true}
)

func validInventory(in protocol.InventoryRequest) bool {
	if len(in.Components) == 0 || len(in.Components) > 100 {
		return false
	}
	for _, c := range in.Components {
		if !componentKinds[c.Kind] || !validText(c.Model, 0, 200) || c.Bytes < 0 || !fingerprintPattern.MatchString(c.Fingerprint) {
			return false
		}
	}
	return true
}
