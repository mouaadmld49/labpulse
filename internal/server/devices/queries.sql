-- name: EnsureSite :one
-- V1 has one site: the first call creates it.
WITH existing AS (SELECT id FROM sites ORDER BY created_at LIMIT 1),
created AS (
    INSERT INTO sites (id, name, created_at) SELECT $1, $2, $3 WHERE NOT EXISTS (SELECT 1 FROM existing)
    RETURNING id
)
SELECT id FROM existing UNION ALL SELECT id FROM created;

-- name: InsertRoom :exec
INSERT INTO rooms (id, site_id, code, name, plan_columns, plan_rows, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListRooms :many
SELECT id, code, name, plan_columns, plan_rows, opening_hours FROM rooms ORDER BY length(code), code;

-- name: GetRoomForUpdate :one
SELECT id, code, name, plan_columns, plan_rows FROM rooms WHERE id = $1 FOR UPDATE;

-- name: UpdateRoom :exec
UPDATE rooms SET name = $2, plan_columns = $3, plan_rows = $4 WHERE id = $1;

-- name: DeleteEmptyRoom :execrows
DELETE FROM rooms r WHERE r.id = $1 AND NOT EXISTS (SELECT 1 FROM devices d WHERE d.room_id = r.id);

-- name: RoomDevices :many
SELECT id, code, seat_x, seat_y FROM devices WHERE room_id = $1 ORDER BY length(code), code, short_code;

-- name: AdoptDevices :exec
-- Computers installed with a code of this room before the room existed.
UPDATE devices SET room_id = $1 WHERE room_id IS NULL AND retired_at IS NULL AND split_part(code, '-', 1) = sqlc.arg(room_code)::text;

-- name: ClearSeats :exec
UPDATE devices SET seat_x = NULL, seat_y = NULL WHERE room_id = $1;

-- name: SetSeat :exec
UPDATE devices SET seat_x = $3, seat_y = $4 WHERE id = $1 AND room_id = $2;

-- name: GetDeviceForUpdate :one
SELECT id, code, short_code, room_id, maintenance_since, retired_at FROM devices WHERE id = $1 FOR UPDATE;

-- name: DeviceByCodeForUpdate :one
SELECT id FROM devices WHERE code = $1 FOR UPDATE;

-- name: PlaceDevice :exec
UPDATE devices SET code = $2, room_id = $3, seat_x = $4, seat_y = $5 WHERE id = $1;

-- name: SetMaintenance :exec
UPDATE devices SET maintenance_since = $2 WHERE id = $1;

-- name: RetireDevice :exec
UPDATE devices SET retired_at = $2, code = NULL, room_id = NULL, seat_x = NULL, seat_y = NULL, maintenance_since = NULL WHERE id = $1;

-- name: RevokeDevice :exec
UPDATE agent_credentials SET revoked_at = $2 WHERE device_id = $1 AND revoked_at IS NULL;

-- name: ClearDuplicate :exec
UPDATE device_presence SET duplicate_since = NULL, previous_instance_id = NULL WHERE device_id = $1;

-- name: UserRooms :many
SELECT room_id FROM user_rooms WHERE user_id = $1;

-- name: DeleteUserRooms :exec
DELETE FROM user_rooms WHERE user_id = $1;

-- name: InsertUserRoom :exec
INSERT INTO user_rooms (user_id, room_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: LatestInventory :one
SELECT components, last_received_at FROM hardware_inventories WHERE device_id = $1 ORDER BY last_received_at DESC LIMIT 1;

-- name: LastContact :one
SELECT max(last_seen_at)::timestamptz FROM device_presence HAVING count(*) > 0;

-- name: RoomIDByCode :one
SELECT id FROM rooms WHERE code = $1;

-- name: InsertToken :exec
INSERT INTO enrollment_tokens (id, token_hash, max_uses, created_at, expires_at) VALUES ($1, $2, $3, $4, $5);

-- name: UseToken :execrows
UPDATE enrollment_tokens SET uses = uses + 1
WHERE token_hash = $1 AND uses < max_uses AND expires_at > sqlc.arg(now);

-- name: InsertDevice :execrows
-- No row when the code or the short code is already taken.
INSERT INTO devices (id, code, short_code, room_id, os, enrolled_at, qr_code) VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT DO NOTHING;

-- name: CodeTaken :one
SELECT EXISTS (SELECT 1 FROM devices WHERE code = $1);

-- name: InsertCredential :exec
INSERT INTO agent_credentials (id, device_id, secret_hash, created_at) VALUES ($1, $2, $3, $4);

-- name: DeviceBySecret :one
SELECT device_id FROM agent_credentials WHERE secret_hash = $1 AND revoked_at IS NULL;

-- name: RevokeCredentials :execrows
UPDATE agent_credentials c SET revoked_at = $2
FROM devices d
WHERE d.id = c.device_id AND c.revoked_at IS NULL AND (d.code = $1 OR d.short_code = $1);

-- name: UpsertPresence :batchexec
INSERT INTO device_presence AS p
    (device_id, last_seen_at, agent_version, instance_id, clock_offset_ms, cpu, ram, temperature)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (device_id) DO UPDATE SET
    last_seen_at = excluded.last_seen_at,
    agent_version = excluded.agent_version,
    instance_id = excluded.instance_id,
    previous_instance_id = CASE WHEN p.instance_id <> excluded.instance_id THEN p.instance_id ELSE p.previous_instance_id END,
    -- A restarted agent never goes back to its former instance: two computers do.
    duplicate_since = CASE WHEN p.previous_instance_id = excluded.instance_id
        THEN coalesce(p.duplicate_since, excluded.last_seen_at) ELSE p.duplicate_since END,
    clock_offset_ms = excluded.clock_offset_ms,
    cpu = excluded.cpu, ram = excluded.ram, temperature = excluded.temperature,
    goodbye_at = NULL, goodbye_reason = NULL;

-- name: SayGoodbye :exec
UPDATE device_presence SET goodbye_at = $3, goodbye_reason = $4 WHERE device_id = $1 AND instance_id = $2;

-- name: ConfirmInventory :execrows
-- Succeeds when the latest inventory has the same content.
UPDATE hardware_inventories h SET last_received_at = $3
WHERE h.content_hash = $2 AND h.id = (
    SELECT i.id FROM hardware_inventories i WHERE i.device_id = $1 ORDER BY i.last_received_at DESC LIMIT 1
);

-- name: InsertInventory :exec
INSERT INTO hardware_inventories (id, device_id, components, content_hash, first_received_at, last_received_at)
VALUES ($1, $2, $3, $4, $5, $5);

-- name: ListDevices :many
SELECT d.id, d.code, d.short_code, d.room_id, d.seat_x, d.seat_y, d.os, d.enrolled_at, d.maintenance_since, d.purchase_year,
       p.last_seen_at, p.cpu, p.ram, p.temperature,
       p.clock_offset_ms, p.duplicate_since, p.goodbye_reason, p.agent_version
FROM devices d LEFT JOIN device_presence p ON p.device_id = d.id
WHERE d.retired_at IS NULL AND (sqlc.narg(device_id)::uuid IS NULL OR d.id = sqlc.narg(device_id))
ORDER BY length(d.code) NULLS FIRST, d.code, d.short_code;

-- name: SetOpeningHours :execrows
UPDATE rooms SET opening_hours = $2 WHERE id = $1;

-- name: SetPurchaseYear :exec
UPDATE devices SET purchase_year = $2 WHERE id = $1;

-- name: FirstBaseline :exec
-- The first inventory of a computer is considered normal.
INSERT INTO hardware_baselines (device_id, components, set_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: AcceptHardware :execrows
UPDATE hardware_baselines b SET components = i.components, set_at = $2
FROM (SELECT l.components FROM hardware_inventories l WHERE l.device_id = $1 ORDER BY l.last_received_at DESC LIMIT 1) i
WHERE b.device_id = $1;

-- name: ChangedHardware :many
-- Latest inventories that differ from the reference. Received twice means confirmed.
SELECT b.device_id, b.components AS reference, i.components AS latest, (i.last_received_at > i.first_received_at)::boolean AS confirmed
FROM hardware_baselines b
CROSS JOIN LATERAL (
    SELECT l.components, l.first_received_at, l.last_received_at FROM hardware_inventories l
    WHERE l.device_id = b.device_id ORDER BY l.last_received_at DESC LIMIT 1
) i
WHERE i.components <> b.components;

-- name: DeviceByQR :one
SELECT id, code, short_code, room_id FROM devices WHERE qr_code = $1 AND retired_at IS NULL;

-- name: RoomQRCodes :many
SELECT code, qr_code FROM devices WHERE room_id = $1 AND code IS NOT NULL ORDER BY length(code), code;

-- name: GetQRCode :one
SELECT qr_code FROM devices WHERE id = $1;

-- name: SetQRCode :exec
UPDATE devices SET qr_code = $2 WHERE id = $1;

-- name: LatestInventories :many
SELECT DISTINCT ON (device_id) device_id, components FROM hardware_inventories ORDER BY device_id, last_received_at DESC;

-- name: DeviceSystem :one
SELECT os FROM devices WHERE id = $1;
