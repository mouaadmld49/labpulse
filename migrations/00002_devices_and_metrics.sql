-- +goose Up
CREATE TABLE sites (
    id         uuid PRIMARY KEY,
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL
);

CREATE TABLE rooms (
    id         uuid PRIMARY KEY,
    site_id    uuid NOT NULL REFERENCES sites (id),
    code       text NOT NULL CHECK (code ~ '^[A-Z0-9]{1,10}$'),
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL,
    CONSTRAINT rooms_code_key UNIQUE (code)
);

CREATE TABLE devices (
    id            uuid PRIMARY KEY,
    -- S1-PC07. Null while the computer waits for a place.
    code          text CHECK (code ~ '^[A-Z0-9]{1,10}-[A-Z0-9]{1,10}$'),
    -- Also shown on the computer itself, to recognise it.
    short_code    text NOT NULL,
    room_id       uuid REFERENCES rooms (id),
    os            text NOT NULL CHECK (os IN ('windows', 'linux')),
    enrolled_at   timestamptz NOT NULL,
    CONSTRAINT devices_code_key UNIQUE (code),
    CONSTRAINT devices_short_code_key UNIQUE (short_code)
);

CREATE TABLE enrollment_tokens (
    id         uuid PRIMARY KEY,
    token_hash bytea NOT NULL,
    max_uses   integer NOT NULL CHECK (max_uses BETWEEN 1 AND 10000),
    uses       integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    CONSTRAINT enrollment_tokens_hash_key UNIQUE (token_hash),
    CONSTRAINT enrollment_tokens_uses CHECK (uses BETWEEN 0 AND max_uses)
);

CREATE TABLE agent_credentials (
    id          uuid PRIMARY KEY,
    device_id   uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    secret_hash bytea NOT NULL,
    created_at  timestamptz NOT NULL,
    revoked_at  timestamptz,
    CONSTRAINT agent_credentials_secret_key UNIQUE (secret_hash)
);
-- Used to revoke the secrets of a device.
CREATE INDEX agent_credentials_device_idx ON agent_credentials (device_id);

-- Last known situation, rewritten every 10 s. Kept out of devices, and with free
-- space in each page so that updates stay cheap.
CREATE TABLE device_presence (
    device_id            uuid PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    last_seen_at         timestamptz NOT NULL,
    agent_version        text NOT NULL,
    instance_id          uuid NOT NULL,
    previous_instance_id uuid,
    -- Set when two computers use the same identity.
    duplicate_since      timestamptz,
    -- Device clock minus server clock.
    clock_offset_ms      bigint NOT NULL,
    cpu                  real CHECK (cpu BETWEEN 0 AND 100),
    ram                  real CHECK (ram BETWEEN 0 AND 100),
    temperature          real CHECK (temperature BETWEEN -40 AND 150),
    goodbye_at           timestamptz,
    goodbye_reason       text CHECK (goodbye_reason IN ('shutdown', 'suspend', 'stop')),
    CONSTRAINT device_presence_goodbye CHECK ((goodbye_at IS NULL) = (goodbye_reason IS NULL))
) WITH (fillfactor = 50);

-- One row per different inventory received.
CREATE TABLE hardware_inventories (
    id                uuid PRIMARY KEY,
    device_id         uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    components        jsonb NOT NULL,
    content_hash      bytea NOT NULL,
    first_received_at timestamptz NOT NULL,
    last_received_at  timestamptz NOT NULL
);
-- Used to read the latest inventory of a device.
CREATE INDEX hardware_inventories_latest_idx ON hardware_inventories (device_id, last_received_at DESC);

CREATE TABLE metrics_minute (
    device_id   uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    minute      timestamptz NOT NULL CHECK (minute = date_trunc('minute', minute, 'UTC')),
    received_at timestamptz NOT NULL,
    samples     smallint NOT NULL CHECK (samples > 0),
    cpu_min real, cpu_avg real, cpu_max real,
    ram_min real, ram_avg real, ram_max real,
    temp_min real, temp_avg real, temp_max real,
    PRIMARY KEY (device_id, minute),
    CONSTRAINT metrics_minute_cpu CHECK (num_nulls(cpu_min, cpu_avg, cpu_max) IN (0, 3) AND 0 <= cpu_min AND cpu_min <= cpu_avg AND cpu_avg <= cpu_max AND cpu_max <= 100),
    CONSTRAINT metrics_minute_ram CHECK (num_nulls(ram_min, ram_avg, ram_max) IN (0, 3) AND 0 <= ram_min AND ram_min <= ram_avg AND ram_avg <= ram_max AND ram_max <= 100),
    CONSTRAINT metrics_minute_temp CHECK (num_nulls(temp_min, temp_avg, temp_max) IN (0, 3) AND -40 <= temp_min AND temp_min <= temp_avg AND temp_avg <= temp_max AND temp_max <= 150)
) PARTITION BY RANGE (minute);

CREATE TABLE volume_metrics (
    device_id   uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    volume      text NOT NULL CHECK (length(volume) BETWEEN 1 AND 32),
    minute      timestamptz NOT NULL,
    total_bytes bigint NOT NULL CHECK (total_bytes > 0),
    used_bytes  bigint NOT NULL CHECK (used_bytes BETWEEN 0 AND total_bytes),
    PRIMARY KEY (device_id, volume, minute)
) PARTITION BY RANGE (minute);

CREATE TABLE metrics_hour (
    device_id uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    hour      timestamptz NOT NULL CHECK (hour = date_trunc('hour', hour, 'UTC')),
    minutes   smallint NOT NULL CHECK (minutes BETWEEN 1 AND 60),
    cpu_min real, cpu_avg real, cpu_max real,
    ram_min real, ram_avg real, ram_max real,
    temp_min real, temp_avg real, temp_max real,
    PRIMARY KEY (device_id, hour)
) PARTITION BY RANGE (hour);

-- Hours to summarise (again), written with the minutes themselves.
CREATE TABLE rollup_pending (
    device_id uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    hour      timestamptz NOT NULL,
    PRIMARY KEY (hour, device_id)
);

-- Last value of each day, for the "disk full" forecast.
CREATE TABLE volume_daily (
    device_id   uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    volume      text NOT NULL,
    day         date NOT NULL,
    minute      timestamptz NOT NULL,
    total_bytes bigint NOT NULL,
    used_bytes  bigint NOT NULL,
    PRIMARY KEY (device_id, volume, day)
);

-- Latest SMART verdict of each disk.
CREATE TABLE disk_health (
    device_id   uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    fingerprint text NOT NULL,
    model       text NOT NULL,
    passed      boolean NOT NULL,
    checked_at  timestamptz NOT NULL,
    PRIMARY KEY (device_id, fingerprint)
);

-- +goose Down
DROP TABLE disk_health, volume_daily, rollup_pending, metrics_hour, volume_metrics, metrics_minute,
    hardware_inventories, device_presence, agent_credentials, enrollment_tokens, devices, rooms, sites;
