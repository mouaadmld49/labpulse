-- +goose Up
ALTER TABLE rooms
    ADD COLUMN plan_columns smallint NOT NULL DEFAULT 6 CHECK (plan_columns BETWEEN 1 AND 20),
    ADD COLUMN plan_rows    smallint NOT NULL DEFAULT 5 CHECK (plan_rows BETWEEN 1 AND 20);

ALTER TABLE devices
    -- Seat on the room plan, from 0, seen with the front of the room at the top.
    ADD COLUMN seat_x smallint CHECK (seat_x BETWEEN 0 AND 19),
    ADD COLUMN seat_y smallint CHECK (seat_y BETWEEN 0 AND 19),
    ADD COLUMN maintenance_since timestamptz,
    -- Replaced or removed computer. Its history stays; it has no code any more.
    ADD COLUMN retired_at timestamptz,
    ADD CONSTRAINT devices_seat CHECK ((seat_x IS NULL) = (seat_y IS NULL) AND (seat_x IS NULL OR room_id IS NOT NULL)),
    ADD CONSTRAINT devices_retired CHECK (retired_at IS NULL OR (code IS NULL AND room_id IS NULL)),
    ADD CONSTRAINT devices_seat_key UNIQUE (room_id, seat_x, seat_y);

-- Rooms that a technician may see.
CREATE TABLE user_rooms (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    room_id uuid NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, room_id)
);

-- +goose Down
DROP TABLE user_rooms;
ALTER TABLE devices DROP COLUMN seat_x, DROP COLUMN seat_y, DROP COLUMN maintenance_since, DROP COLUMN retired_at;
ALTER TABLE rooms DROP COLUMN plan_columns, DROP COLUMN plan_rows;
