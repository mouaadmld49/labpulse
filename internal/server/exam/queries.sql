-- name: InsertSession :execrows
INSERT INTO exam_sessions (id, room_id, name, starts_at, ends_at, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListSessions :many
-- Coming exams, and those of the last days.
SELECT * FROM exam_sessions WHERE cancelled_at IS NULL AND ends_at > sqlc.arg(since)::timestamptz ORDER BY starts_at, id;

-- name: CancelSession :execrows
UPDATE exam_sessions SET cancelled_at = $2 WHERE id = $1 AND cancelled_at IS NULL;

-- name: InsertCheck :exec
INSERT INTO exam_checks (id, room_id, session_id, checked_at, checked_by, ready, total, devices) VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: RoomChecks :many
SELECT * FROM exam_checks WHERE room_id = $1 ORDER BY checked_at DESC LIMIT 10;

-- name: LatestChecks :many
SELECT DISTINCT ON (session_id) session_id, checked_at, ready, total FROM exam_checks
WHERE session_id = ANY (sqlc.arg(sessions)::uuid[]) ORDER BY session_id, checked_at DESC;
