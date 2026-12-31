-- name: EnsureSite :one
-- V1 has one site: the first call creates it.
WITH existing AS (SELECT id FROM sites ORDER BY created_at LIMIT 1),
created AS (
    INSERT INTO sites (id, name, created_at) SELECT $1, $2, $3 WHERE NOT EXISTS (SELECT 1 FROM existing)
    RETURNING id
)
SELECT id FROM existing UNION ALL SELECT id FROM created;

-- name: InsertRoom :exec
INSERT INTO rooms (id, site_id, code, name, created_at) VALUES ($1, $2, $3, $4, $5);

-- name: RoomIDByCode :one
SELECT id FROM rooms WHERE code = $1;

-- name: InsertToken :exec
INSERT INTO enrollment_tokens (id, token_hash, max_uses, created_at, expires_at) VALUES ($1, $2, $3, $4, $5);

-- name: UseToken :execrows
UPDATE enrollment_tokens SET uses = uses + 1
WHERE token_hash = $1 AND uses < max_uses AND expires_at > sqlc.arg(now);

-- name: InsertDevice :execrows
-- No row when the code or the short code is already taken.
INSERT INTO devices (id, code, short_code, room_id, os, enrolled_at) VALUES ($1, $2, $3, $4, $5, $6)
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
SELECT d.id, d.code, d.short_code, d.os, p.last_seen_at, p.cpu, p.ram, p.temperature,
       p.clock_offset_ms, p.duplicate_since, p.goodbye_reason, p.agent_version
FROM devices d LEFT JOIN device_presence p ON p.device_id = d.id
ORDER BY d.code NULLS FIRST, d.short_code;
