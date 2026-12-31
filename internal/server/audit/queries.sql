-- name: InsertEntry :exec
INSERT INTO audit_log (id, at, actor_id, action, target_type, target_id, details)
VALUES ($1, $2, $3, $4, $5, $6, $7);
