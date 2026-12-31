-- name: InsertMinute :batchexec
INSERT INTO metrics_minute (device_id, minute, received_at, samples,
    cpu_min, cpu_avg, cpu_max, ram_min, ram_avg, ram_max, temp_min, temp_avg, temp_max)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (device_id, minute) DO NOTHING;

-- name: MarkHour :batchexec
-- DO UPDATE, not DO NOTHING: it locks the row, so a summary running at the same
-- time waits for these minutes instead of missing them.
INSERT INTO rollup_pending (hour, device_id) VALUES ($1, $2)
ON CONFLICT (hour, device_id) DO UPDATE SET hour = excluded.hour;

-- name: InsertVolume :batchexec
INSERT INTO volume_metrics (device_id, volume, minute, total_bytes, used_bytes) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT DO NOTHING;

-- name: UpsertVolumeDay :batchexec
INSERT INTO volume_daily AS d (device_id, volume, day, minute, total_bytes, used_bytes) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (device_id, volume, day) DO UPDATE
SET minute = excluded.minute, total_bytes = excluded.total_bytes, used_bytes = excluded.used_bytes
WHERE excluded.minute >= d.minute;

-- name: UpsertDiskHealth :batchexec
-- With the same time, the newest message wins: an agent that restarts within a
-- minute sends a new check for that same minute.
INSERT INTO disk_health AS h (device_id, fingerprint, model, passed, checked_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (device_id, fingerprint) DO UPDATE
SET model = excluded.model, passed = excluded.passed, checked_at = excluded.checked_at
WHERE excluded.checked_at >= h.checked_at;

-- name: TakePendingHours :many
DELETE FROM rollup_pending p USING (
    SELECT r.hour, r.device_id FROM rollup_pending r WHERE r.hour <= sqlc.arg(until)
    ORDER BY r.hour, r.device_id LIMIT sqlc.arg(max_rows) FOR UPDATE SKIP LOCKED
) t
WHERE p.hour = t.hour AND p.device_id = t.device_id
RETURNING p.device_id, p.hour;

-- name: SummariseHour :batchexec
-- Averages are weighted by the number of samples.
INSERT INTO metrics_hour (device_id, hour, minutes,
    cpu_min, cpu_avg, cpu_max, ram_min, ram_avg, ram_max, temp_min, temp_avg, temp_max)
SELECT m.device_id, sqlc.arg(hour)::timestamptz, count(*),
    min(cpu_min), sum(cpu_avg * samples) / sum(samples) FILTER (WHERE cpu_avg IS NOT NULL), max(cpu_max),
    min(ram_min), sum(ram_avg * samples) / sum(samples) FILTER (WHERE ram_avg IS NOT NULL), max(ram_max),
    min(temp_min), sum(temp_avg * samples) / sum(samples) FILTER (WHERE temp_avg IS NOT NULL), max(temp_max)
FROM metrics_minute m
WHERE m.device_id = sqlc.arg(device_id) AND m.minute >= sqlc.arg(hour)::timestamptz
  AND m.minute < sqlc.arg(hour)::timestamptz + interval '1 hour'
GROUP BY m.device_id
ON CONFLICT (device_id, hour) DO UPDATE SET minutes = excluded.minutes,
    cpu_min = excluded.cpu_min, cpu_avg = excluded.cpu_avg, cpu_max = excluded.cpu_max,
    ram_min = excluded.ram_min, ram_avg = excluded.ram_avg, ram_max = excluded.ram_max,
    temp_min = excluded.temp_min, temp_avg = excluded.temp_avg, temp_max = excluded.temp_max;

-- name: DeleteOldVolumeDays :execrows
DELETE FROM volume_daily WHERE day < $1;

-- name: LatestVolumes :many
-- A disk removed for more than two days is not shown.
SELECT DISTINCT ON (v.volume) v.volume, v.minute, v.total_bytes, v.used_bytes FROM volume_daily v
WHERE v.device_id = $1 AND v.minute > (SELECT max(l.minute) FROM volume_daily l WHERE l.device_id = $1) - interval '2 days'
ORDER BY v.volume, v.day DESC;

-- name: DiskHealthOf :many
SELECT fingerprint, model, passed, checked_at FROM disk_health WHERE device_id = $1 ORDER BY model, fingerprint;

-- name: RecentMinutes :many
SELECT device_id, minute, ram_avg, temp_avg FROM metrics_minute WHERE minute > sqlc.arg(since) ORDER BY device_id, minute;

-- name: TemperatureHours :many
SELECT hour, temp_avg::real AS temp FROM metrics_hour
WHERE device_id = $1 AND hour >= sqlc.arg(since) AND temp_avg IS NOT NULL ORDER BY hour;

-- name: VolumeDays :many
SELECT device_id, volume, day, minute, total_bytes, used_bytes FROM volume_daily WHERE day >= sqlc.arg(since) ORDER BY device_id, volume, day;

-- name: FailingDisks :many
-- A disk not checked for a day, while the computer was on, has been removed.
SELECT h.device_id, h.model FROM disk_health h
WHERE NOT h.passed AND NOT EXISTS (
    SELECT 1 FROM metrics_minute m WHERE m.device_id = h.device_id AND m.minute > h.checked_at + interval '1 day')
ORDER BY h.device_id, h.model;

-- name: MinuteCounts :many
-- Late minutes waited on the computer during a cut.
SELECT device_id, count(*) AS received,
    count(*) FILTER (WHERE received_at > minute + interval '5 minutes') AS late,
    max(minute)::timestamptz AS last_minute
FROM metrics_minute WHERE minute >= sqlc.arg(since) GROUP BY device_id;

-- name: MinuteGaps :many
SELECT g.device_id, g.previous::timestamptz AS last_minute, g.minute AS next_minute FROM (
    SELECT device_id, minute, lag(minute) OVER (PARTITION BY device_id ORDER BY minute) AS previous
    FROM metrics_minute WHERE minute >= sqlc.arg(since)
) g
WHERE g.minute > g.previous + interval '1 minute' ORDER BY g.previous, g.device_id;
