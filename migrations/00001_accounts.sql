-- +goose Up
CREATE TABLE users (
    id                   uuid PRIMARY KEY,
    email                text NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
    display_name         text NOT NULL CHECK (length(display_name) BETWEEN 1 AND 100),
    role                 text NOT NULL CHECK (role IN ('admin', 'manager', 'technician', 'direction')),
    password_hash        text NOT NULL,
    -- Encrypted with the server key. Set but not enabled while enrolment is unfinished.
    totp_secret          bytea,
    totp_enabled_at      timestamptz,
    -- Last accepted 30 s time step: a code can never be used twice.
    totp_last_step       bigint NOT NULL DEFAULT 0,
    disabled_at          timestamptz,
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL,
    CONSTRAINT users_email_key UNIQUE (email),
    CONSTRAINT users_totp_secret_present CHECK (totp_enabled_at IS NULL OR totp_secret IS NOT NULL)
);

CREATE TABLE recovery_codes (
    id        uuid PRIMARY KEY,
    user_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash bytea NOT NULL,
    used_at   timestamptz,
    CONSTRAINT recovery_codes_user_code_key UNIQUE (user_id, code_hash)
);

CREATE TABLE sessions (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- SHA-256 of the cookie value: a database leak does not give usable sessions.
    token_hash   bytea NOT NULL,
    mfa_passed   boolean NOT NULL,
    created_at   timestamptz NOT NULL,
    last_seen_at timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    CONSTRAINT sessions_token_hash_key UNIQUE (token_hash),
    CONSTRAINT sessions_expiry CHECK (expires_at > created_at)
);
-- Used to end every session of a user.
CREATE INDEX sessions_user_id_idx ON sessions (user_id);

CREATE TABLE audit_log (
    id          uuid PRIMARY KEY,
    at          timestamptz NOT NULL,
    -- Null when the action comes from the command line or an unknown visitor.
    actor_id    uuid REFERENCES users (id),
    action      text NOT NULL CHECK (length(action) BETWEEN 1 AND 100),
    target_type text NOT NULL,
    target_id   text NOT NULL,
    details     jsonb NOT NULL DEFAULT '{}'
);

-- +goose Down
DROP TABLE audit_log;
DROP TABLE sessions;
DROP TABLE recovery_codes;
DROP TABLE users;
