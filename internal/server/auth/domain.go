// Package auth manages accounts, sessions, two-factor authentication and roles.
package auth

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 authenticator apps use HMAC-SHA1.
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Role of an account. The QR code visitor has no account, so no role here.
type Role string

// Roles from the specification.
const (
	RoleAdmin      Role = "admin"
	RoleManager    Role = "manager"
	RoleTechnician Role = "technician"
	RoleDirection  Role = "direction"
)

// Permission is what a route asks for.
type Permission string

// Permissions.
const (
	// PermManageUsers allows listing, creating and changing accounts.
	PermManageUsers Permission = "users.manage"
	// PermView allows seeing rooms and computers. A technician sees only the
	// rooms given to them.
	PermView Permission = "rooms.view"
	// PermMaintain allows marking a computer as being repaired.
	PermMaintain Permission = "devices.maintain"
	// PermManageRooms allows changing rooms, plans and enrolment.
	PermManageRooms Permission = "rooms.manage"
	// PermHandleAlerts allows telling that an alert is being dealt with.
	PermHandleAlerts Permission = "alerts.handle"
	// PermWorkTickets allows acting on tickets, and not only reading them.
	PermWorkTickets Permission = "tickets.work"
	// PermOrganiseTickets allows giving tickets to others and changing priorities.
	PermOrganiseTickets Permission = "tickets.organise"
	// PermCheckExam allows checking a room before an exam.
	PermCheckExam Permission = "exams.check"
	// PermPlanExam allows announcing an exam.
	PermPlanExam Permission = "exams.plan"
	// PermReports allows reading and downloading the reports.
	PermReports Permission = "reports.read"
)

// rolePermissions is the only place where rights are granted.
var rolePermissions = map[Role]map[Permission]bool{
	RoleAdmin:      {PermManageUsers: true, PermView: true, PermMaintain: true, PermManageRooms: true, PermHandleAlerts: true, PermWorkTickets: true, PermOrganiseTickets: true, PermCheckExam: true, PermPlanExam: true, PermReports: true},
	RoleManager:    {PermView: true, PermMaintain: true, PermHandleAlerts: true, PermWorkTickets: true, PermOrganiseTickets: true, PermCheckExam: true, PermPlanExam: true, PermReports: true},
	RoleTechnician: {PermView: true, PermMaintain: true, PermWorkTickets: true, PermCheckExam: true},
	RoleDirection:  {PermView: true, PermReports: true},
}

// SeesAllRooms tells whether r is not limited to some rooms.
func (r Role) SeesAllRooms() bool { return r != RoleTechnician }

// Valid tells whether r is a known role.
func (r Role) Valid() bool { _, ok := rolePermissions[r]; return ok }

// Can tells whether r holds p. Anything not granted is refused.
func (r Role) Can(p Permission) bool { return rolePermissions[r][p] }

// RequiresTOTP tells whether two-factor authentication is mandatory.
func (r Role) RequiresTOTP() bool { return r == RoleAdmin }

// Domain errors.
var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrWrongPassword      = errors.New("wrong current password")
	ErrInvalidCode        = errors.New("invalid code")
	ErrTooManyAttempts    = errors.New("too many attempts")
	ErrNoSession          = errors.New("no valid session")
	ErrWrongState         = errors.New("not possible in the current state")
	ErrEmailTaken         = errors.New("email already used")
	ErrNotFound           = errors.New("account not found")
	ErrOwnAccount         = errors.New("cannot change own role or status")
	ErrInvalidEmail       = errors.New("invalid email")
	ErrInvalidName        = errors.New("invalid name")
	ErrInvalidRole        = errors.New("invalid role")
	ErrWeakPassword       = errors.New("password must have 12 to 128 characters")
)

// User is an account.
type User struct {
	ID            uuid.UUID
	Email         string
	DisplayName   string
	Role          Role
	TOTPEnabled   bool
	Disabled      bool
	CreatedAt     time.Time
	passwordHash  string
	encryptedTOTP []byte
}

// SessionState says what a signed-in person can do next.
type SessionState string

// Session states. Only StateActive gives access to the application.
const (
	StateActive            SessionState = "active"
	StateTOTPRequired      SessionState = "totp_required"
	StateTOTPSetupRequired SessionState = "totp_setup_required"
)

// Session lifetimes.
const (
	sessionLifetime = 12 * time.Hour
	sessionIdle     = 2 * time.Hour
	pendingLifetime = 15 * time.Minute
)

// StateOf computes the session state from the account as it is now, so promoting
// somebody to administrator applies immediately.
func StateOf(u User, mfaPassed bool) SessionState {
	switch {
	case u.TOTPEnabled && !mfaPassed:
		return StateTOTPRequired
	case !u.TOTPEnabled && u.Role.RequiresTOTP():
		return StateTOTPSetupRequired
	default:
		return StateActive
	}
}

func lifetimeFor(s SessionState) time.Duration {
	if s == StateActive {
		return sessionLifetime
	}
	return pendingLifetime
}

// NormalizeEmail trims, lowercases and checks an email address.
func NormalizeEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || len(s) > 254 {
		return "", ErrInvalidEmail
	}
	return s, nil
}

// NormalizeName trims and checks a display name.
func NormalizeName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < 1 || n > 100 || strings.ContainsRune(s, 0) {
		return "", ErrInvalidName
	}
	return s, nil
}

// CheckPassword applies the length rule. Length matters more than symbols.
func CheckPassword(s string) error {
	if n := utf8.RuneCountInString(s); n < 12 || n > 128 {
		return ErrWeakPassword
	}
	return nil
}

const totpStep = 30

var totpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func totpCode(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step)) //nolint:gosec // step is a positive Unix time.
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// matchTOTP returns the time step for which code is right. One step of clock
// drift is accepted on each side; steps up to lastStep were already used.
func matchTOTP(secret []byte, code string, now time.Time, lastStep int64) (int64, bool) {
	current := now.Unix() / totpStep
	for step := current - 1; step <= current+1; step++ {
		if step > lastStep && hmac.Equal([]byte(totpCode(secret, step)), []byte(code)) {
			return step, true
		}
	}
	return 0, false
}

func totpURI(secret []byte, email string) string {
	q := url.Values{"secret": {totpEncoding.EncodeToString(secret)}, "issuer": {"LabPulse"}}
	return "otpauth://totp/" + url.PathEscape("LabPulse:"+email) + "?" + q.Encode()
}

// cleanCode removes the separators people type in codes.
func cleanCode(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(s))
}
