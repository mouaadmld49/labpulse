package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argonParams follow the OWASP advice with a margin: 64 MiB, 3 passes.
type argonParams struct {
	memoryKiB uint32
	passes    uint32
	threads   uint8
}

var defaultArgon = argonParams{memoryKiB: 64 * 1024, passes: 3, threads: 1}

// argonSlots bounds the memory that parallel sign-ins can use (4 x 64 MiB).
var argonSlots = make(chan struct{}, 4)

func argonKey(ctx context.Context, password string, salt []byte, p argonParams) ([]byte, error) {
	select {
	case argonSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-argonSlots }()
	return argon2.IDKey([]byte(password), salt, p.passes, p.memoryKiB, p.threads, 32), nil
}

func hashPassword(ctx context.Context, password string) (string, error) {
	salt := randomBytes(16)
	p := defaultArgon
	key, err := argonKey(ctx, password, salt, p)
	if err != nil {
		return "", err
	}
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		p.memoryKiB, p.passes, p.threads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

func verifyPassword(ctx context.Context, encoded, password string) (bool, error) {
	errFormat := errors.New("unreadable password hash")
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, errFormat
	}
	var p argonParams
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.memoryKiB, &p.passes, &p.threads); err != nil {
		return false, errFormat
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) != 32 {
		return false, errFormat
	}
	got, err := argonKey(ctx, password, salt, p)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// randomBytes never fails: crypto/rand stops the program if the system cannot
// provide randomness.
func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func newToken() string { return base64.RawURLEncoding.EncodeToString(randomBytes(32)) }

func sha(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

// newRecoveryCodes returns ten codes of 80 random bits, shown as XXXX-XXXX-XXXX-XXXX.
func newRecoveryCodes() []string {
	codes := make([]string, 10)
	for i := range codes {
		s := totpEncoding.EncodeToString(randomBytes(10))
		codes[i] = s[0:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:16]
	}
	return codes
}

// sealer encrypts TOTP secrets, bound to the account they belong to.
type sealer struct{ aead cipher.AEAD }

func newSealer(key []byte) (sealer, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return sealer{}, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	return sealer{aead: aead}, err
}

func (s sealer) seal(plain, owner []byte) []byte {
	return s.aead.Seal(nil, nil, plain, owner) //nolint:gosec // this AEAD draws its own random nonce.
}

func (s sealer) open(sealed, owner []byte) ([]byte, error) {
	plain, err := s.aead.Open(nil, nil, sealed, owner)
	if err != nil {
		return nil, errors.New("cannot decrypt the TOTP secret: was LABPULSE_SECRET_KEY changed?")
	}
	return plain, nil
}
