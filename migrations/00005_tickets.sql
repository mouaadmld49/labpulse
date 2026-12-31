-- +goose Up
-- Random code printed on the computer. It follows the seat: see ReplaceDevice.
ALTER TABLE devices ADD COLUMN qr_code text;
UPDATE devices SET qr_code = substr(encode(sha256(uuid_send(gen_random_uuid()) || uuid_send(gen_random_uuid())), 'hex'), 1, 20);
ALTER TABLE devices ALTER COLUMN qr_code SET NOT NULL,
    ADD CONSTRAINT devices_qr_code_key UNIQUE (qr_code),
    ADD CONSTRAINT devices_qr_code_format CHECK (qr_code ~ '^[a-z0-9]{16,20}$');

CREATE TABLE tickets (
    id          uuid PRIMARY KEY,
    -- Short number that people can say aloud.
    number      bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
    device_id   uuid NOT NULL REFERENCES devices (id),
    -- Name and room at creation.
    label       text NOT NULL,
    room_id     uuid REFERENCES rooms (id) ON DELETE SET NULL,
    kind        text NOT NULL CHECK (kind IN ('screen', 'input', 'no_boot', 'disk', 'network', 'other')),
    source      text NOT NULL CHECK (source IN ('qr', 'staff', 'alert')),
    status      text NOT NULL CHECK (status IN ('open', 'in_progress', 'closed')),
    impact      smallint NOT NULL CHECK (impact BETWEEN 1 AND 3),
    urgency     smallint NOT NULL CHECK (urgency BETWEEN 1 AND 3),
    priority    smallint NOT NULL CHECK (priority BETWEEN 1 AND 4),
    assignee_id uuid REFERENCES users (id),
    created_at  timestamptz NOT NULL,
    closed_at   timestamptz,
    -- fixed: a real breakdown was repaired. no_fault: nothing was wrong.
    outcome     text CHECK (outcome IN ('fixed', 'no_fault')),
    CONSTRAINT tickets_number_key UNIQUE (number),
    CONSTRAINT tickets_closed CHECK ((status = 'closed') = (closed_at IS NOT NULL) AND (closed_at IS NULL) = (outcome IS NULL))
);
-- Two reports of the same kind on one computer join the same ticket.
CREATE UNIQUE INDEX tickets_one_open_idx ON tickets (device_id, kind) WHERE status <> 'closed';
CREATE INDEX tickets_device_idx ON tickets (device_id, created_at DESC);
CREATE INDEX tickets_closed_idx ON tickets (closed_at DESC, id DESC) WHERE status = 'closed';

-- What a visitor wrote. Kept apart from the history, because it must be erased.
CREATE TABLE ticket_reports (
    id         uuid PRIMARY KEY,
    ticket_id  uuid NOT NULL REFERENCES tickets (id),
    created_at timestamptz NOT NULL,
    name       text CHECK (length(name) BETWEEN 1 AND 100),
    comment    text CHECK (length(comment) BETWEEN 1 AND 1000)
);
CREATE INDEX ticket_reports_ticket_idx ON ticket_reports (ticket_id);

CREATE TABLE ticket_attachments (
    id         uuid PRIMARY KEY,
    ticket_id  uuid NOT NULL REFERENCES tickets (id),
    created_at timestamptz NOT NULL,
    -- Always a JPEG made by the server, never the original file.
    jpeg       bytea NOT NULL
);
CREATE INDEX ticket_attachments_ticket_idx ON ticket_attachments (ticket_id);

-- History of a ticket. Only additions.
CREATE TABLE ticket_events (
    id         uuid PRIMARY KEY,
    ticket_id  uuid NOT NULL REFERENCES tickets (id),
    at         timestamptz NOT NULL,
    -- Empty for a visitor.
    actor_name text NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('created', 'reported', 'photo', 'comment', 'assigned', 'unassigned', 'started', 'priority', 'closed', 'reopened')),
    details    jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX ticket_events_ticket_idx ON ticket_events (ticket_id, at);

-- +goose StatementBegin
CREATE FUNCTION refuse_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the history of a ticket cannot be changed';
END $$;
-- +goose StatementEnd
CREATE TRIGGER ticket_events_append_only BEFORE UPDATE OR DELETE ON ticket_events
    FOR EACH ROW EXECUTE FUNCTION refuse_change();

-- +goose Down
DROP TABLE ticket_events, ticket_attachments, ticket_reports, tickets;
DROP FUNCTION refuse_change;
ALTER TABLE devices DROP COLUMN qr_code;
