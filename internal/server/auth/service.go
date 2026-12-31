package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/server/audit"
	"labpulse/internal/server/platform"
)

// AuditLog records administration actions. Implemented by audit.Log.
type AuditLog interface {
	Record(ctx context.Context, e audit.Entry) error
}

// Service holds the account and session rules.
type Service struct {
	db    *platform.DB
	repo  repository
	audit AuditLog
	clock platform.Clock
	seal  sealer
	// dummyHash is checked when the account does not exist, so that response
	// time does not reveal which emails are registered.
	dummyHash string

	perCaller  *platform.Limiter
	perAddress *platform.Limiter
	perAccount *platform.Limiter
	perCode    *platform.Limiter
}

// NewService builds the auth service.
func NewService(db *platform.DB, log AuditLog, clock platform.Clock, secretKey []byte) (*Service, error) {
	seal, err := newSealer(secretKey)
	if err != nil {
		return nil, err
	}
	dummy, err := hashPassword(context.Background(), newToken())
	if err != nil {
		return nil, err
	}
	const window = 15 * time.Minute
	return &Service{
		db: db, repo: repository{db: db}, audit: log, clock: clock, seal: seal, dummyHash: dummy,
		perCaller:  platform.NewLimiter(clock, 5, window),
		perAddress: platform.NewLimiter(clock, 50, window),
		perAccount: platform.NewLimiter(clock, 20, window),
		perCode:    platform.NewLimiter(clock, 5, window),
	}, nil
}

// Principal is the person behind a request.
type Principal struct {
	User      User
	State     SessionState
	sessionID uuid.UUID
}

// Login checks a password and opens a session. The session may still need a
// second factor: see Principal.State.
func (s *Service) Login(ctx context.Context, email, password, ip string) (Principal, string, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return Principal{}, "", ErrInvalidCredentials
	}
	caller := ip + "|" + email
	if !s.perAddress.Take(ip) || !s.perCaller.Take(caller) || !s.perAccount.Take(email) {
		return Principal{}, "", ErrTooManyAttempts
	}
	user, err := s.repo.userByEmail(ctx, email)
	known := err == nil
	if errors.Is(err, ErrNotFound) {
		user.passwordHash = s.dummyHash
	} else if err != nil {
		return Principal{}, "", err
	}
	ok, err := verifyPassword(ctx, user.passwordHash, password)
	if err != nil {
		return Principal{}, "", err
	}
	if !ok || !known || user.Disabled {
		return Principal{}, "", ErrInvalidCredentials
	}
	s.perCaller.Reset(caller)
	s.perAccount.Reset(email)

	state := StateOf(user, false)
	token := newToken()
	if err := s.repo.insertSession(ctx, user.ID, token, false, s.clock.Now(), lifetimeFor(state)); err != nil {
		return Principal{}, "", err
	}
	return Principal{User: user, State: state}, token, nil
}

// Authenticate finds the person behind a session token.
func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	sess, user, err := s.repo.sessionByToken(ctx, token)
	if errors.Is(err, ErrNotFound) {
		return Principal{}, ErrNoSession
	}
	if err != nil {
		return Principal{}, err
	}
	now := s.clock.Now()
	if user.Disabled || !now.Before(sess.expiresAt) || now.Sub(sess.lastSeenAt) >= sessionIdle {
		return Principal{}, ErrNoSession
	}
	// One write per minute is enough to follow activity.
	if now.Sub(sess.lastSeenAt) >= time.Minute {
		if err := s.repo.touchSession(ctx, sess.id, now); err != nil {
			return Principal{}, err
		}
	}
	return Principal{User: user, State: StateOf(user, sess.mfaPassed), sessionID: sess.id}, nil
}

// Logout ends the current session.
func (s *Service) Logout(ctx context.Context, p Principal) error {
	return s.repo.deleteSession(ctx, p.sessionID)
}

// SetupTOTP creates a new secret, not active until EnableTOTP confirms it.
func (s *Service) SetupTOTP(ctx context.Context, p Principal) (secret, uri string, err error) {
	raw := randomBytes(20)
	err = s.db.InTx(ctx, func(ctx context.Context) error {
		user, _, err := s.repo.lockUser(ctx, p.User.ID)
		if err != nil {
			return err
		}
		if user.TOTPEnabled {
			return ErrWrongState
		}
		return s.repo.setTOTPSecret(ctx, user.ID, s.seal.seal(raw, user.ID[:]), s.clock.Now())
	})
	if err != nil {
		return "", "", err
	}
	return totpEncoding.EncodeToString(raw), totpURI(raw, p.User.Email), nil
}

// EnableTOTP confirms the secret with a first code. It returns the recovery
// codes, shown only once, and the token of a new, fully authenticated session.
func (s *Service) EnableTOTP(ctx context.Context, p Principal, code string) (codes []string, token string, err error) {
	if !s.perCode.Take(p.User.ID.String()) {
		return nil, "", ErrTooManyAttempts
	}
	codes = newRecoveryCodes()
	err = s.db.InTx(ctx, func(ctx context.Context) error {
		user, _, err := s.repo.lockUser(ctx, p.User.ID)
		if err != nil {
			return err
		}
		if user.TOTPEnabled || user.encryptedTOTP == nil {
			return ErrWrongState
		}
		secret, err := s.seal.open(user.encryptedTOTP, user.ID[:])
		if err != nil {
			return err
		}
		now := s.clock.Now()
		step, ok := matchTOTP(secret, cleanCode(code), now, 0)
		if !ok {
			return ErrInvalidCode
		}
		if err := s.repo.enableTOTP(ctx, user.ID, step, codes, now); err != nil {
			return err
		}
		// Sessions opened with the password alone must not survive.
		if err := s.repo.deleteUserSessions(ctx, user.ID); err != nil {
			return err
		}
		if token, err = s.openFullSession(ctx, user.ID, now); err != nil {
			return err
		}
		return s.record(ctx, &user.ID, "totp.enabled", user.ID, nil)
	})
	if err != nil {
		return nil, "", err
	}
	s.perCode.Reset(p.User.ID.String())
	return codes, token, nil
}

// VerifyTOTP completes a sign-in with a TOTP or a recovery code, and replaces
// the pending session by a full one.
func (s *Service) VerifyTOTP(ctx context.Context, p Principal, code string) (token string, err error) {
	if p.State != StateTOTPRequired {
		return "", ErrWrongState
	}
	if !s.perCode.Take(p.User.ID.String()) {
		return "", ErrTooManyAttempts
	}
	code = cleanCode(code)
	err = s.db.InTx(ctx, func(ctx context.Context) error {
		user, lastStep, err := s.repo.lockUser(ctx, p.User.ID)
		if err != nil {
			return err
		}
		if !user.TOTPEnabled {
			return ErrWrongState
		}
		secret, err := s.seal.open(user.encryptedTOTP, user.ID[:])
		if err != nil {
			return err
		}
		now := s.clock.Now()
		var ok bool
		if step, match := matchTOTP(secret, code, now, lastStep); match {
			ok, err = s.repo.advanceTOTPStep(ctx, user.ID, step)
		} else if ok, err = s.repo.useRecoveryCode(ctx, user.ID, code, now); ok && err == nil {
			err = s.record(ctx, &user.ID, "recovery_code.used", user.ID, nil)
		}
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalidCode
		}
		if err := s.repo.deleteSession(ctx, p.sessionID); err != nil {
			return err
		}
		token, err = s.openFullSession(ctx, user.ID, now)
		return err
	})
	if err != nil {
		return "", err
	}
	s.perCode.Reset(p.User.ID.String())
	return token, nil
}

func (s *Service) openFullSession(ctx context.Context, userID uuid.UUID, now time.Time) (string, error) {
	token := newToken()
	return token, s.repo.insertSession(ctx, userID, token, true, now, sessionLifetime)
}

// NewUser describes an account to create.
type NewUser struct {
	Email       string
	DisplayName string
	Role        Role
	Password    string
}

// CreateUser adds an account. actor is nil when it comes from the command line.
func (s *Service) CreateUser(ctx context.Context, actor *uuid.UUID, n NewUser) (User, error) {
	email, err := NormalizeEmail(n.Email)
	if err != nil {
		return User{}, err
	}
	name, err := NormalizeName(n.DisplayName)
	if err != nil {
		return User{}, err
	}
	if !n.Role.Valid() {
		return User{}, ErrInvalidRole
	}
	if err := CheckPassword(n.Password); err != nil {
		return User{}, err
	}
	hash, err := hashPassword(ctx, n.Password)
	if err != nil {
		return User{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return User{}, err
	}
	user := User{ID: id, Email: email, DisplayName: name, Role: n.Role, passwordHash: hash, CreatedAt: s.clock.Now()}
	err = s.db.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.insertUser(ctx, user); err != nil {
			return err
		}
		return s.record(ctx, actor, "user.created", id, map[string]any{"role": n.Role})
	})
	return user, err
}

// ListUsers returns up to limit accounts whose email comes after the cursor.
func (s *Service) ListUsers(ctx context.Context, after string, limit int32) ([]User, error) {
	return s.repo.listUsers(ctx, after, limit)
}

// UserChange lists the fields to change; nil means unchanged.
type UserChange struct {
	DisplayName *string
	Role        *Role
	Disabled    *bool
	// Password is a new password, for somebody who forgot the old one.
	Password *string
}

// UpdateUser changes an account. Changing the role or disabling the account ends
// its sessions. Nobody can do that to their own account, so an administrator
// always remains.
func (s *Service) UpdateUser(ctx context.Context, actor, id uuid.UUID, c UserChange) (User, error) {
	var user User
	var hash string
	if c.Password != nil {
		if actor == id { // needs the current password: see ChangePassword
			return User{}, ErrOwnAccount
		}
		var err error
		if err = CheckPassword(*c.Password); err != nil {
			return User{}, err
		}
		if hash, err = hashPassword(ctx, *c.Password); err != nil {
			return User{}, err
		}
	}
	err := s.db.InTx(ctx, func(ctx context.Context) error {
		var err error
		if user, _, err = s.repo.lockUser(ctx, id); err != nil {
			return err
		}
		before := user
		if c.DisplayName != nil {
			if user.DisplayName, err = NormalizeName(*c.DisplayName); err != nil {
				return err
			}
		}
		if c.Role != nil {
			if !c.Role.Valid() {
				return ErrInvalidRole
			}
			user.Role = *c.Role
		}
		if c.Disabled != nil {
			user.Disabled = *c.Disabled
		}
		rights := user.Role != before.Role || user.Disabled != before.Disabled
		if rights && actor == id {
			return ErrOwnAccount
		}
		if err := s.repo.updateUser(ctx, user, s.clock.Now()); err != nil {
			return err
		}
		if hash != "" {
			if err := s.repo.setPassword(ctx, id, hash, s.clock.Now()); err != nil {
				return err
			}
		}
		if rights || hash != "" {
			if err := s.repo.deleteUserSessions(ctx, id); err != nil {
				return err
			}
		}
		return s.record(ctx, &actor, "user.updated", id, map[string]any{
			"role": user.Role, "disabled": user.Disabled, "name_changed": user.DisplayName != before.DisplayName,
			"password_changed": hash != "",
		})
	})
	return user, err
}

// ChangePassword replaces the password of the person signed in, and ends their
// other sessions.
func (s *Service) ChangePassword(ctx context.Context, p Principal, current, next string) error {
	if err := CheckPassword(next); err != nil {
		return err
	}
	if !s.perCode.Take(p.User.ID.String()) {
		return ErrTooManyAttempts
	}
	ok, err := verifyPassword(ctx, p.User.passwordHash, current)
	if err != nil {
		return err
	}
	if !ok {
		return ErrWrongPassword
	}
	hash, err := hashPassword(ctx, next)
	if err != nil {
		return err
	}
	s.perCode.Reset(p.User.ID.String())
	return s.db.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.setPassword(ctx, p.User.ID, hash, s.clock.Now()); err != nil {
			return err
		}
		if err := s.repo.deleteOtherSessions(ctx, p.User.ID, p.sessionID); err != nil {
			return err
		}
		return s.record(ctx, &p.User.ID, "password.changed", p.User.ID, nil)
	})
}

// ResetTOTP removes the second factor of a locked-out person. Command line only.
func (s *Service) ResetTOTP(ctx context.Context, email string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		user, err := s.repo.userByEmail(ctx, email)
		if err != nil {
			return err
		}
		if err := s.repo.clearTOTP(ctx, user.ID, s.clock.Now()); err != nil {
			return err
		}
		if err := s.repo.deleteUserSessions(ctx, user.ID); err != nil {
			return err
		}
		return s.record(ctx, nil, "totp.reset", user.ID, nil)
	})
}

// CleanSessions deletes expired sessions.
func (s *Service) CleanSessions(ctx context.Context) (int64, error) {
	return s.repo.deleteStaleSessions(ctx, s.clock.Now())
}

func (s *Service) record(ctx context.Context, actor *uuid.UUID, action string, target uuid.UUID, details map[string]any) error {
	return s.audit.Record(ctx, audit.Entry{
		Actor: actor, Action: action, TargetType: "user", TargetID: target.String(), Details: details,
	})
}

// Colleague is a person who can be given work.
type Colleague struct {
	ID   uuid.UUID
	Name string
	Role Role
}

// Colleagues lists the active accounts that can work on a ticket.
func (s *Service) Colleagues(ctx context.Context) ([]Colleague, error) {
	rows, err := s.repo.q(ctx).ListAssignable(ctx)
	out := make([]Colleague, len(rows))
	for i, r := range rows {
		out[i] = Colleague{r.ID, r.DisplayName, Role(r.Role)}
	}
	return out, err
}
