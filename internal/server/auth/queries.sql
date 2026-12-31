-- name: InsertUser :exec
INSERT INTO users (id, email, display_name, role, password_hash, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $6);

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: GetUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: ListUsers :many
-- Cursor pagination on the unique email.
SELECT * FROM users WHERE email > sqlc.arg(after)::text ORDER BY email LIMIT sqlc.arg(max_rows);

-- name: UpdateUser :exec
UPDATE users SET display_name = $2, role = $3, disabled_at = $4, updated_at = $5 WHERE id = $1;

-- name: SetTOTPSecret :exec
UPDATE users SET totp_secret = $2, updated_at = $3 WHERE id = $1;

-- name: EnableTOTP :exec
UPDATE users SET totp_enabled_at = $2, totp_last_step = $3, updated_at = $2 WHERE id = $1;

-- name: ClearTOTP :exec
UPDATE users SET totp_secret = NULL, totp_enabled_at = NULL, totp_last_step = 0, updated_at = $2 WHERE id = $1;

-- name: AdvanceTOTPStep :execrows
UPDATE users SET totp_last_step = $2 WHERE id = $1 AND totp_last_step < $2;

-- name: InsertRecoveryCode :exec
INSERT INTO recovery_codes (id, user_id, code_hash) VALUES ($1, $2, $3);

-- name: DeleteRecoveryCodes :exec
DELETE FROM recovery_codes WHERE user_id = $1;

-- name: UseRecoveryCode :execrows
UPDATE recovery_codes SET used_at = $3 WHERE user_id = $1 AND code_hash = $2 AND used_at IS NULL;

-- name: InsertSession :exec
INSERT INTO sessions (id, user_id, token_hash, mfa_passed, created_at, last_seen_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $5, $6);

-- name: GetSession :one
SELECT sqlc.embed(s), sqlc.embed(u)
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1;

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = $2 WHERE id = $1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id = $1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = $1;

-- name: DeleteStaleSessions :execrows
DELETE FROM sessions WHERE expires_at <= sqlc.arg(now) OR last_seen_at <= sqlc.arg(idle_since);

-- name: SetPassword :exec
UPDATE users SET password_hash = $2, updated_at = $3 WHERE id = $1;

-- name: DeleteOtherSessions :exec
DELETE FROM sessions WHERE user_id = $1 AND id <> $2;

-- name: ListAssignable :many
SELECT id, display_name, role FROM users
WHERE disabled_at IS NULL AND role IN ('admin', 'manager', 'technician') ORDER BY display_name, id;
