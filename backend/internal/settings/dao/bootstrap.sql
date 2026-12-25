-- name: GetSettingsExistence :one
SELECT
    EXISTS (SELECT 1 FROM ch_convert_settings WHERE id = 1)        AS has_ch_convert,
    EXISTS (SELECT 1 FROM dandanplay_settings WHERE id = 1)        AS has_dandanplay,
    EXISTS (SELECT 1 FROM catalog_source_settings WHERE id = 1)    AS has_catalog_source,
    EXISTS (SELECT 1 FROM sync_settings WHERE id = 1)              AS has_sync,
    EXISTS (SELECT 1 FROM follow_settings WHERE id = 1)            AS has_follow,
    EXISTS (SELECT 1 FROM scheduled_fetch_settings WHERE id = 1)   AS has_scheduled_fetch,
    EXISTS (SELECT 1 FROM danmaku_file_settings WHERE id = 1)      AS has_danmaku_file,
    EXISTS (SELECT 1 FROM source_bilibili_settings WHERE id = 1)   AS has_source_bilibili,
    EXISTS (SELECT 1 FROM source_bahamut_settings WHERE id = 1)    AS has_source_bahamut,
    EXISTS (SELECT 1 FROM source_animeko_settings WHERE id = 1)    AS has_source_animeko,
    EXISTS (SELECT 1 FROM source_dandanplay_settings WHERE id = 1) AS has_source_dandanplay;

-- name: HasCatalogSourceSettings :one
SELECT EXISTS (SELECT 1 FROM catalog_source_settings WHERE id = 1);

-- name: InsertChConvertSettingsIfMissing :exec
INSERT INTO ch_convert_settings (id, mode, updated_at)
VALUES (1, $1, $2)
ON CONFLICT (id) DO NOTHING;

-- name: InsertDandanplaySettingsIfMissing :exec
INSERT INTO dandanplay_settings (id, token, updated_at)
VALUES (1, $1, $2)
ON CONFLICT (id) DO NOTHING;

-- name: InsertCatalogSourceSettingsIfMissing :exec
INSERT INTO catalog_source_settings (id, kind, updated_at)
VALUES (1, $1, $2)
ON CONFLICT (id) DO NOTHING;

-- name: InsertCatalogSourceJellyfinSettingsIfMissing :exec
INSERT INTO catalog_source_jellyfin_settings (
    catalog_source_id,
    kind,
    url,
    public_url,
    api_key,
    libraries,
    list_timeout_ms,
    poster_timeout_ms,
    updated_at
)
VALUES (1, 'jellyfin', $1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (catalog_source_id) DO NOTHING;

-- name: InsertSyncSettingsIfMissing :exec
INSERT INTO sync_settings (id, interval_ms, keep_runs, updated_at)
VALUES (1, $1, $2, $3)
ON CONFLICT (id) DO NOTHING;

-- name: InsertFollowSettingsIfMissing :exec
INSERT INTO follow_settings (id, scan_interval_ms, check_interval_ms, updated_at)
VALUES (1, $1, $2, $3)
ON CONFLICT (id) DO NOTHING;

-- name: InsertScheduledFetchSettingsIfMissing :exec
INSERT INTO scheduled_fetch_settings (id, interval_ms, window_ms, updated_at)
VALUES (1, $1, $2, $3)
ON CONFLICT (id) DO NOTHING;

-- name: InsertDanmakuFileSettingsIfMissing :exec
INSERT INTO danmaku_file_settings (
    id,
    max_files,
    max_file_mb,
    max_upload_mb,
    season_max_files,
    season_max_upload_mb,
    updated_at
)
VALUES (1, $1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO NOTHING;

-- name: InsertSourceBilibiliSettingsIfMissing :exec
INSERT INTO source_bilibili_settings (
    id,
    sessdata,
    requests_per_second,
    burst,
    fetch_concurrency,
    request_timeout_ms,
    updated_at
)
VALUES (1, $1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO NOTHING;

-- name: InsertSourceBahamutSettingsIfMissing :exec
INSERT INTO source_bahamut_settings (
    id,
    requests_per_second,
    burst,
    request_timeout_ms,
    proxy,
    updated_at
)
VALUES (1, $1, $2, $3, $4, $5)
ON CONFLICT (id) DO NOTHING;

-- name: InsertSourceAnimekoSettingsIfMissing :exec
INSERT INTO source_animeko_settings (
    id,
    base_url,
    rate_limit_ms,
    proxy,
    updated_at
)
VALUES (1, $1, $2, $3, $4)
ON CONFLICT (id) DO NOTHING;

-- name: InsertSourceDandanplaySettingsIfMissing :exec
INSERT INTO source_dandanplay_settings (
    id,
    app_id,
    app_secret,
    with_related,
    base_url,
    rate_limit_ms,
    proxy,
    updated_at
)
VALUES (1, $1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (id) DO NOTHING;
