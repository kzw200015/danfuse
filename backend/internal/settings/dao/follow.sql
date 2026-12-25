-- name: UpdateFollowSettings :exec
INSERT INTO follow_settings (id, scan_interval_ms, check_interval_ms, updated_at)
VALUES (1, @scan_interval_ms, @check_interval_ms, @updated_at)
ON CONFLICT (id) DO UPDATE
SET scan_interval_ms  = EXCLUDED.scan_interval_ms,
    check_interval_ms = EXCLUDED.check_interval_ms,
    updated_at        = EXCLUDED.updated_at;
