-- name: UpdateSyncSettings :exec
INSERT INTO sync_settings (id, interval_ms, keep_runs, updated_at)
VALUES (1, @interval_ms, @keep_runs, @updated_at)
ON CONFLICT (id) DO UPDATE
SET interval_ms = EXCLUDED.interval_ms,
    keep_runs   = EXCLUDED.keep_runs,
    updated_at  = EXCLUDED.updated_at;
