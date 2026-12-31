package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"labpulse/internal/server/auth/authdb"
	"labpulse/internal/server/platform"
)

type session struct {
	id         uuid.UUID
	mfaPassed  bool
	lastSeenAt time.Time
	expiresAt  time.Time
}

// repository is the only code that touches the auth tables.
type repository struct{ db *platform.DB }

func (r repository) q(ctx context.Context) *authdb.Queries { return authdb.New(r.db.Conn(ctx)) }

func toUser(u authdb.User) User {
	return User{
		ID: u.ID, Email: u.Email, DisplayName: u.DisplayName, Role: Role(u.Role),
		TOTPEnabled: u.TotpEnabledAt != nil, Disabled: u.DisabledAt != nil, CreatedAt: u.CreatedAt,
		passwordHash: u.PasswordHash, encryptedTOTP: u.TotpSecret,
	}
}

func (r repository) insertUser(ctx context.Context, u User) error {
	err := r.q(ctx).InsertUser(ctx, authdb.InsertUserParams{
		ID: u.ID, Email: u.Email, DisplayName: u.DisplayName, Role: string(u.Role),
		PasswordHash: u.passwordHash, CreatedAt: u.CreatedAt,
	})
	if platform.IsUniqueViolation(err, "users_email_key") {
		return ErrEmailTaken
	}
	return err
}

func (r repository) userByEmail(ctx context.Context, email string) (User, error) {
	u, err := r.q(ctx).GetUserByEmail(ctx, email)
	return toUser(u), notFound(err)
}

// lockUser reads an account and blocks other changes until the transaction ends.
func (r repository) lockUser(ctx context.Context, id uuid.UUID) (User, int64, error) {
	u, err := r.q(ctx).GetUserForUpdate(ctx, id)
	return toUser(u), u.TotpLastStep, notFound(err)
}

func (r repository) listUsers(ctx context.Context, after string, limit int32) ([]User, error) {
	rows, err := r.q(ctx).ListUsers(ctx, authdb.ListUsersParams{After: after, MaxRows: limit})
	users := make([]User, len(rows))
	for i, row := range rows {
		users[i] = toUser(row)
	}
	return users, err
}

func (r repository) updateUser(ctx context.Context, u User, now time.Time) error {
	var disabledAt *time.Time
	if u.Disabled {
		disabledAt = &now
	}
	return r.q(ctx).UpdateUser(ctx, authdb.UpdateUserParams{
		ID: u.ID, DisplayName: u.DisplayName, Role: string(u.Role), DisabledAt: disabledAt, UpdatedAt: now,
	})
}

func (r repository) setPassword(ctx context.Context, id uuid.UUID, hash string, now time.Time) error {
	return r.q(ctx).SetPassword(ctx, authdb.SetPasswordParams{ID: id, PasswordHash: hash, UpdatedAt: now})
}

func (r repository) deleteOtherSessions(ctx context.Context, user, keep uuid.UUID) error {
	return r.q(ctx).DeleteOtherSessions(ctx, authdb.DeleteOtherSessionsParams{UserID: user, ID: keep})
}

func (r repository) setTOTPSecret(ctx context.Context, id uuid.UUID, sealed []byte, now time.Time) error {
	return r.q(ctx).SetTOTPSecret(ctx, authdb.SetTOTPSecretParams{ID: id, TotpSecret: sealed, UpdatedAt: now})
}

func (r repository) enableTOTP(ctx context.Context, id uuid.UUID, step int64, codes []string, now time.Time) error {
	q := r.q(ctx)
	if err := q.EnableTOTP(ctx, authdb.EnableTOTPParams{ID: id, TotpEnabledAt: &now, TotpLastStep: step}); err != nil {
		return err
	}
	if err := q.DeleteRecoveryCodes(ctx, id); err != nil {
		return err
	}
	for _, c := range codes {
		codeID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		err = q.InsertRecoveryCode(ctx, authdb.InsertRecoveryCodeParams{ID: codeID, UserID: id, CodeHash: sha(cleanCode(c))})
		if err != nil {
			return err
		}
	}
	return nil
}

func (r repository) clearTOTP(ctx context.Context, id uuid.UUID, now time.Time) error {
	if err := r.q(ctx).DeleteRecoveryCodes(ctx, id); err != nil {
		return err
	}
	return r.q(ctx).ClearTOTP(ctx, authdb.ClearTOTPParams{ID: id, UpdatedAt: now})
}

func (r repository) advanceTOTPStep(ctx context.Context, id uuid.UUID, step int64) (bool, error) {
	n, err := r.q(ctx).AdvanceTOTPStep(ctx, authdb.AdvanceTOTPStepParams{ID: id, TotpLastStep: step})
	return n == 1, err
}

func (r repository) useRecoveryCode(ctx context.Context, id uuid.UUID, code string, now time.Time) (bool, error) {
	n, err := r.q(ctx).UseRecoveryCode(ctx, authdb.UseRecoveryCodeParams{UserID: id, CodeHash: sha(code), UsedAt: &now})
	return n == 1, err
}

func (r repository) insertSession(ctx context.Context, userID uuid.UUID, token string, mfa bool, now time.Time, ttl time.Duration) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return r.q(ctx).InsertSession(ctx, authdb.InsertSessionParams{
		ID: id, UserID: userID, TokenHash: sha(token), MfaPassed: mfa, CreatedAt: now, ExpiresAt: now.Add(ttl),
	})
}

func (r repository) sessionByToken(ctx context.Context, token string) (session, User, error) {
	row, err := r.q(ctx).GetSession(ctx, sha(token))
	s := session{
		id: row.Session.ID, mfaPassed: row.Session.MfaPassed,
		lastSeenAt: row.Session.LastSeenAt, expiresAt: row.Session.ExpiresAt,
	}
	return s, toUser(row.User), notFound(err)
}

func (r repository) touchSession(ctx context.Context, id uuid.UUID, now time.Time) error {
	return r.q(ctx).TouchSession(ctx, authdb.TouchSessionParams{ID: id, LastSeenAt: now})
}

func (r repository) deleteSession(ctx context.Context, id uuid.UUID) error {
	return r.q(ctx).DeleteSession(ctx, id)
}

func (r repository) deleteUserSessions(ctx context.Context, userID uuid.UUID) error {
	return r.q(ctx).DeleteUserSessions(ctx, userID)
}

func (r repository) deleteStaleSessions(ctx context.Context, now time.Time) (int64, error) {
	return r.q(ctx).DeleteStaleSessions(ctx, authdb.DeleteStaleSessionsParams{Now: now, IdleSince: now.Add(-sessionIdle)})
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
