-- name: InsertTicket :one
-- No row when a ticket of the same kind is already open on this computer.
INSERT INTO tickets (id, device_id, label, room_id, kind, source, status, impact, urgency, priority, created_at)
VALUES ($1, $2, $3, $4, $5, $6, 'open', $7, $8, $9, $10)
ON CONFLICT (device_id, kind) WHERE status <> 'closed' DO NOTHING
RETURNING number;

-- name: OpenTicketOf :one
SELECT * FROM tickets WHERE device_id = $1 AND kind = $2 AND status <> 'closed' FOR UPDATE;

-- name: GetTicket :one
SELECT * FROM tickets WHERE id = $1;

-- name: GetTicketForUpdate :one
SELECT * FROM tickets WHERE id = $1 FOR UPDATE;

-- name: ListOpenTickets :many
SELECT * FROM tickets WHERE status <> 'closed' ORDER BY priority, created_at;

-- name: ListClosedTickets :many
SELECT * FROM tickets
WHERE status = 'closed'
  AND (sqlc.arg(all_rooms)::boolean OR room_id = ANY (sqlc.arg(rooms)::uuid[]) OR assignee_id = sqlc.arg(viewer))
  AND (sqlc.narg(room)::uuid IS NULL OR room_id = sqlc.narg(room))
  AND (NOT sqlc.arg(mine)::boolean OR assignee_id = sqlc.arg(viewer))
  AND (closed_at, id) < (sqlc.arg(before_at)::timestamptz, sqlc.arg(before_id)::uuid)
ORDER BY closed_at DESC, id DESC LIMIT sqlc.arg(max_rows);

-- name: ListDeviceTickets :many
SELECT * FROM tickets WHERE device_id = $1 ORDER BY created_at DESC LIMIT 20;

-- name: CountRepairs :one
SELECT count(*) FROM tickets WHERE device_id = $1 AND outcome = 'fixed' AND closed_at > sqlc.arg(since)::timestamptz;

-- name: SetAssignee :exec
UPDATE tickets SET assignee_id = $2 WHERE id = $1;

-- name: SetPriority :exec
UPDATE tickets SET impact = $2, urgency = $3, priority = $4 WHERE id = $1;

-- name: SetStatus :exec
UPDATE tickets SET status = $2, closed_at = $3, outcome = $4 WHERE id = $1;

-- name: InsertEvent :exec
INSERT INTO ticket_events (id, ticket_id, at, actor_name, kind, details) VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListEvents :many
SELECT * FROM ticket_events WHERE ticket_id = $1 ORDER BY at, id;

-- name: InsertReport :exec
INSERT INTO ticket_reports (id, ticket_id, created_at, name, comment) VALUES ($1, $2, $3, $4, $5);

-- name: ListReports :many
SELECT * FROM ticket_reports WHERE ticket_id = $1 AND (name IS NOT NULL OR comment IS NOT NULL) ORDER BY created_at;

-- name: InsertPhoto :execrows
-- A ticket keeps ten photos at most.
INSERT INTO ticket_attachments (id, ticket_id, created_at, jpeg)
SELECT $1, $2, $3, $4 WHERE (SELECT count(*) FROM ticket_attachments a WHERE a.ticket_id = $2) < 10;

-- name: ListPhotos :many
SELECT id, created_at FROM ticket_attachments WHERE ticket_id = $1 ORDER BY created_at, id;

-- name: GetPhoto :one
SELECT jpeg FROM ticket_attachments WHERE id = $1 AND ticket_id = $2;

-- name: EraseNames :execrows
UPDATE ticket_reports SET name = NULL WHERE name IS NOT NULL AND created_at < sqlc.arg(before)::timestamptz;

-- name: EraseComments :execrows
UPDATE ticket_reports r SET name = NULL, comment = NULL FROM tickets t
WHERE t.id = r.ticket_id AND t.closed_at < sqlc.arg(before)::timestamptz AND (r.comment IS NOT NULL OR r.name IS NOT NULL);

-- name: ErasePhotos :execrows
DELETE FROM ticket_attachments a USING tickets t WHERE t.id = a.ticket_id AND t.closed_at < sqlc.arg(before)::timestamptz;

-- name: TicketsDuring :many
-- Tickets that were open at some moment of a period.
SELECT * FROM tickets WHERE created_at < sqlc.arg(until)::timestamptz AND (closed_at IS NULL OR closed_at >= sqlc.arg(since)::timestamptz)
ORDER BY created_at, id;

-- name: RepairsByDevice :many
SELECT device_id, count(*) AS repairs FROM tickets WHERE outcome = 'fixed' AND closed_at > sqlc.arg(since)::timestamptz GROUP BY device_id;
