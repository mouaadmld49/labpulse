package auth

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTOTPReferenceVectors(t *testing.T) {
	// RFC 6238, appendix B (SHA-1), last six digits.
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471",
		1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := totpCode(secret, unix/totpStep); got != want {
			t.Errorf("time %d: got %s, want %s", unix, got, want)
		}
	}
}

func TestMatchTOTP(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(1_800_000_000, 0)
	current := now.Unix() / totpStep
	tests := []struct {
		name     string
		code     string
		lastStep int64
		want     bool
	}{
		{"current step", totpCode(secret, current), 0, true},
		{"phone 30 s late", totpCode(secret, current-1), 0, true},
		{"phone 30 s early", totpCode(secret, current+1), 0, true},
		{"phone 60 s late", totpCode(secret, current-2), 0, false},
		{"already used", totpCode(secret, current), current, false},
		{"older than the last used", totpCode(secret, current-1), current, false},
		{"empty", "", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, got := matchTOTP(secret, tt.code, now, tt.lastStep); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStateOf(t *testing.T) {
	tests := []struct {
		role         Role
		enabled, mfa bool
		want         SessionState
	}{
		{RoleAdmin, false, false, StateTOTPSetupRequired},
		{RoleAdmin, true, false, StateTOTPRequired},
		{RoleAdmin, true, true, StateActive},
		// The factor was removed after sign-in: it must be set up again.
		{RoleAdmin, false, true, StateTOTPSetupRequired},
		{RoleManager, false, false, StateActive},
		{RoleManager, true, false, StateTOTPRequired},
		{RoleTechnician, false, false, StateActive},
		{RoleDirection, false, false, StateActive},
	}
	for _, tt := range tests {
		if got := StateOf(User{Role: tt.role, TOTPEnabled: tt.enabled}, tt.mfa); got != tt.want {
			t.Errorf("%s enabled=%v mfa=%v: got %s, want %s", tt.role, tt.enabled, tt.mfa, got, tt.want)
		}
	}
}

func TestUnknownRoleHasNoRight(t *testing.T) {
	if Role("root").Valid() || Role("root").Can(PermManageUsers) || Role("").Can(PermManageUsers) {
		t.Error("an unknown role must not have any right")
	}
}

func TestNormalizeEmail(t *testing.T) {
	if got, err := NormalizeEmail("  Admin@Ecole.MA "); err != nil || got != "admin@ecole.ma" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, bad := range []string{"", "admin", "a@b@c", "Admin <a@b.ma>", "a b@c.ma", strings.Repeat("a", 250) + "@b.ma"} {
		if _, err := NormalizeEmail(bad); !errors.Is(err, ErrInvalidEmail) {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestCheckPasswordCountsCharactersNotBytes(t *testing.T) {
	if CheckPassword("كلمةالسرطويلة") != nil { // 13 letters
		t.Error("a long Arabic password must be accepted")
	}
	if CheckPassword("كلمةالسر") == nil { // 8 letters, 16 bytes
		t.Error("a short Arabic password must be refused")
	}
	if CheckPassword(strings.Repeat("a", 129)) == nil {
		t.Error("129 characters must be refused")
	}
}

func TestPasswordHash(t *testing.T) {
	hash, err := hashPassword(t.Context(), "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := verifyPassword(t.Context(), hash, "correct horse battery"); !ok || err != nil {
		t.Errorf("right password refused: %v", err)
	}
	if ok, _ := verifyPassword(t.Context(), hash, "correct horse batterz"); ok {
		t.Error("wrong password accepted")
	}
	if _, err := verifyPassword(t.Context(), "$argon2id$broken", "x"); err == nil {
		t.Error("a broken hash must be an error")
	}
}

func TestSealedSecretBelongsToOneAccount(t *testing.T) {
	s, err := newSealer(randomBytes(32))
	if err != nil {
		t.Fatal(err)
	}
	sealed := s.seal([]byte("secret"), []byte("alice"))
	if got, err := s.open(sealed, []byte("alice")); err != nil || string(got) != "secret" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := s.open(sealed, []byte("bob")); err == nil {
		t.Error("a secret copied to another account must not open")
	}
}
