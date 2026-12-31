-- +goose Up
CREATE TABLE exam_sessions (
    id           uuid PRIMARY KEY,
    room_id      uuid NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    starts_at    timestamptz NOT NULL,
    ends_at      timestamptz NOT NULL,
    created_by   text NOT NULL,
    created_at   timestamptz NOT NULL,
    cancelled_at timestamptz,
    CONSTRAINT exam_sessions_order CHECK (ends_at > starts_at)
);
-- Used to know which exams are near.
CREATE INDEX exam_sessions_end_idx ON exam_sessions (ends_at) WHERE cancelled_at IS NULL;

CREATE TABLE exam_checks (
    id         uuid PRIMARY KEY,
    room_id    uuid NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    session_id uuid REFERENCES exam_sessions (id),
    checked_at timestamptz NOT NULL,
    checked_by text NOT NULL,
    ready      integer NOT NULL CHECK (ready BETWEEN 0 AND total),
    total      integer NOT NULL,
    -- State of each computer at that moment.
    devices    jsonb NOT NULL
);
CREATE INDEX exam_checks_room_idx ON exam_checks (room_id, checked_at DESC);

-- +goose Down
DROP TABLE exam_checks, exam_sessions;
