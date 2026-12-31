-- name: OpenAlerts :many
SELECT * FROM alerts WHERE resolved_at IS NULL ORDER BY severity, opened_at DESC;

-- name: PastAlerts :many
SELECT * FROM alerts
WHERE resolved_at IS NOT NULL AND (sqlc.arg(all_rooms)::boolean OR room_id = ANY (sqlc.arg(rooms)::uuid[]))
  AND (opened_at, id) < (sqlc.arg(before_at)::timestamptz, sqlc.arg(before_id)::uuid)
ORDER BY opened_at DESC, id DESC LIMIT sqlc.arg(max_rows);

-- name: DeviceAlerts :many
SELECT * FROM alerts WHERE device_id = $1 ORDER BY resolved_at IS NOT NULL, opened_at DESC LIMIT 20;

-- name: InsertAlert :execrows
INSERT INTO alerts (id, device_id, rule, severity, details, label, room_id, opened_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (device_id, rule) WHERE resolved_at IS NULL DO NOTHING;

-- name: ResolveAlert :execrows
UPDATE alerts SET resolved_at = $2 WHERE id = $1 AND resolved_at IS NULL;

-- name: SetDetails :exec
UPDATE alerts SET details = $2 WHERE id = $1;

-- name: AcknowledgeAlert :execrows
UPDATE alerts SET acknowledged_at = $2, acknowledged_by = $3 WHERE id = $1 AND resolved_at IS NULL AND acknowledged_at IS NULL;

-- name: OpenIncidents :many
SELECT i.id, i.room_id, i.opened_at, i.recovering_at, i.acknowledged_at, i.acknowledged_by,
       array_agg(d.device_id)::uuid[] AS devices
FROM incidents i JOIN incident_devices d ON d.incident_id = i.id
WHERE i.resolved_at IS NULL GROUP BY i.id ORDER BY i.opened_at DESC;

-- name: PastIncidents :many
SELECT i.id, i.room_id, i.opened_at, i.resolved_at, i.acknowledged_at, i.acknowledged_by,
       (SELECT count(*) FROM incident_devices d WHERE d.incident_id = i.id)::int AS devices
FROM incidents i WHERE i.resolved_at IS NOT NULL ORDER BY i.opened_at DESC LIMIT 50;

-- name: InsertIncident :execrows
INSERT INTO incidents (id, room_id, opened_at) VALUES ($1, $2, $3)
ON CONFLICT (room_id) WHERE resolved_at IS NULL DO NOTHING;

-- name: AddIncidentDevice :exec
INSERT INTO incident_devices (incident_id, device_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: SetRecovering :exec
UPDATE incidents SET recovering_at = $2 WHERE id = $1;

-- name: ResolveIncident :execrows
UPDATE incidents SET resolved_at = $2 WHERE id = $1 AND resolved_at IS NULL;

-- name: AcknowledgeIncident :execrows
UPDATE incidents SET acknowledged_at = $2, acknowledged_by = $3 WHERE id = $1 AND resolved_at IS NULL AND acknowledged_at IS NULL;

-- name: ListRules :many
SELECT * FROM alert_rules;

-- name: UpsertRule :exec
INSERT INTO alert_rules (room_id, rule, enabled, open_at, close_at, minutes) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (room_id, rule) DO UPDATE
SET enabled = excluded.enabled, open_at = excluded.open_at, close_at = excluded.close_at, minutes = excluded.minutes;

-- name: AlertsDuring :many
SELECT * FROM alerts WHERE opened_at >= sqlc.arg(since)::timestamptz AND opened_at < sqlc.arg(until)::timestamptz ORDER BY opened_at, id;

-- name: IncidentsDuring :many
SELECT room_id, opened_at FROM incidents WHERE opened_at >= sqlc.arg(since)::timestamptz AND opened_at < sqlc.arg(until)::timestamptz ORDER BY opened_at;
