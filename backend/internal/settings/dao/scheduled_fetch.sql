-- name: UpdateScheduledFetchSettings :exec
INSERT INTO scheduled_fetch_settings (id, interval_ms, window_ms, updated_at)
VALUES (1, @interval_ms, @window_ms, @updated_at)
ON CONFLICT (id) DO UPDATE
SET interval_ms = EXCLUDED.interval_ms,
    window_ms   = EXCLUDED.window_ms,
    updated_at  = EXCLUDED.updated_at;
