-- name: UpdateDandanplaySettings :exec
INSERT INTO dandanplay_settings (id, token, updated_at)
VALUES (1, @token, @updated_at)
ON CONFLICT (id) DO UPDATE
SET token      = EXCLUDED.token,
    updated_at = EXCLUDED.updated_at;

-- name: UpdateChConvertSettings :exec
INSERT INTO ch_convert_settings (id, mode, updated_at)
VALUES (1, @mode, @updated_at)
ON CONFLICT (id) DO UPDATE
SET mode       = EXCLUDED.mode,
    updated_at = EXCLUDED.updated_at;

-- name: UpdateSyncSettings :exec
INSERT INTO sync_settings (id, interval_ms, keep_runs, updated_at)
VALUES (1, @interval_ms, @keep_runs, @updated_at)
ON CONFLICT (id) DO UPDATE
SET interval_ms = EXCLUDED.interval_ms,
    keep_runs   = EXCLUDED.keep_runs,
    updated_at  = EXCLUDED.updated_at;

-- name: UpdateFollowSettings :exec
INSERT INTO follow_settings (id, scan_interval_ms, check_interval_ms, updated_at)
VALUES (1, @scan_interval_ms, @check_interval_ms, @updated_at)
ON CONFLICT (id) DO UPDATE
SET scan_interval_ms  = EXCLUDED.scan_interval_ms,
    check_interval_ms = EXCLUDED.check_interval_ms,
    updated_at        = EXCLUDED.updated_at;

-- name: UpdateScheduledFetchSettings :exec
INSERT INTO scheduled_fetch_settings (id, interval_ms, window_ms, updated_at)
VALUES (1, @interval_ms, @window_ms, @updated_at)
ON CONFLICT (id) DO UPDATE
SET interval_ms = EXCLUDED.interval_ms,
    window_ms   = EXCLUDED.window_ms,
    updated_at  = EXCLUDED.updated_at;

-- name: UpdateDanmakuFileSettings :exec
INSERT INTO danmaku_file_settings (
    id, max_files, max_file_mb, max_upload_mb, season_max_files, season_max_upload_mb, updated_at
)
VALUES (
    1, @max_files, @max_file_mb, @max_upload_mb, @season_max_files, @season_max_upload_mb, @updated_at
)
ON CONFLICT (id) DO UPDATE
SET max_files            = EXCLUDED.max_files,
    max_file_mb          = EXCLUDED.max_file_mb,
    max_upload_mb        = EXCLUDED.max_upload_mb,
    season_max_files     = EXCLUDED.season_max_files,
    season_max_upload_mb = EXCLUDED.season_max_upload_mb,
    updated_at           = EXCLUDED.updated_at;
