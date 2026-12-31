-- +goose Up
ALTER TABLE rooms ADD COLUMN opening_hours jsonb NOT NULL
    -- Monday to Sunday; null means closed. Default: Monday to Saturday, 8:00 to 18:00.
    DEFAULT '[{"open":"08:00","close":"18:00"},{"open":"08:00","close":"18:00"},{"open":"08:00","close":"18:00"},{"open":"08:00","close":"18:00"},{"open":"08:00","close":"18:00"},{"open":"08:00","close":"18:00"},null]'
    CHECK (jsonb_typeof(opening_hours) = 'array' AND jsonb_array_length(opening_hours) = 7);

ALTER TABLE devices ADD COLUMN purchase_year smallint CHECK (purchase_year BETWEEN 1990 AND 2100);

-- Hardware considered normal for a computer.
CREATE TABLE hardware_baselines (
    device_id  uuid PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    components jsonb NOT NULL,
    set_at     timestamptz NOT NULL
);
INSERT INTO hardware_baselines (device_id, components, set_at)
SELECT DISTINCT ON (device_id) device_id, components, last_received_at
FROM hardware_inventories ORDER BY device_id, last_received_at DESC;

-- Settings that differ from the default ones. Unused columns are null.
CREATE TABLE alert_rules (
    room_id  uuid NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    rule     text NOT NULL,
    enabled  boolean NOT NULL,
    open_at  real,
    close_at real,
    minutes  smallint,
    PRIMARY KEY (room_id, rule)
);

CREATE TABLE alerts (
    id              uuid PRIMARY KEY,
    device_id       uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    rule            text NOT NULL,
    severity        text NOT NULL CHECK (severity IN ('critical', 'medium')),
    details         jsonb NOT NULL,
    -- Name and room at that moment: a computer may be moved or replaced later.
    label           text NOT NULL,
    room_id         uuid REFERENCES rooms (id) ON DELETE SET NULL,
    opened_at       timestamptz NOT NULL,
    resolved_at     timestamptz,
    acknowledged_at timestamptz,
    acknowledged_by text,
    CHECK (resolved_at IS NULL OR resolved_at >= opened_at)
);
-- One open alert per computer and rule, whatever happens.
CREATE UNIQUE INDEX alerts_one_open_idx ON alerts (device_id, rule) WHERE resolved_at IS NULL;
-- Used by the history of a computer.
CREATE INDEX alerts_device_idx ON alerts (device_id, opened_at DESC);
-- Used by the list of past alerts.
CREATE INDEX alerts_past_idx ON alerts (opened_at DESC, id DESC) WHERE resolved_at IS NOT NULL;

CREATE TABLE incidents (
    id              uuid PRIMARY KEY,
    room_id         uuid NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    opened_at       timestamptz NOT NULL,
    -- Since when most computers are back.
    recovering_at   timestamptz,
    resolved_at     timestamptz,
    acknowledged_at timestamptz,
    acknowledged_by text
);
CREATE UNIQUE INDEX incidents_one_open_idx ON incidents (room_id) WHERE resolved_at IS NULL;

CREATE TABLE incident_devices (
    incident_id uuid NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
    device_id   uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    PRIMARY KEY (incident_id, device_id)
);

-- Events written in the same transaction as the change they announce.
CREATE TABLE outbox (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    type       text NOT NULL,
    payload    jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    sent_at    timestamptz
);
CREATE INDEX outbox_waiting_idx ON outbox (id) WHERE sent_at IS NULL;

-- The alert engine reads the last minutes of every computer. Rows arrive in
-- order of time, so this index stays tiny.
CREATE INDEX metrics_minute_time_idx ON metrics_minute USING brin (minute) WITH (pages_per_range = 16);

-- +goose Down
DROP INDEX metrics_minute_time_idx;
DROP TABLE outbox, incident_devices, incidents, alerts, alert_rules, hardware_baselines;
ALTER TABLE devices DROP COLUMN purchase_year;
ALTER TABLE rooms DROP COLUMN opening_hours;
