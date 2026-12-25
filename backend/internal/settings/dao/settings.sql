-- name: GetChConvertSettings :one
SELECT mode, updated_at
FROM ch_convert_settings
WHERE id = 1;

-- name: GetDandanplaySettings :one
SELECT token, updated_at
FROM dandanplay_settings
WHERE id = 1;

-- name: GetCatalogSourceSettings :one
SELECT
    cs.kind,
    cs.updated_at,
    jf.url               AS jellyfin_url,
    jf.public_url        AS jellyfin_public_url,
    jf.api_key           AS jellyfin_api_key,
    jf.libraries         AS jellyfin_libraries,
    jf.list_timeout_ms   AS jellyfin_list_timeout_ms,
    jf.poster_timeout_ms AS jellyfin_poster_timeout_ms
FROM catalog_source_settings cs
LEFT JOIN catalog_source_jellyfin_settings jf
       ON jf.catalog_source_id = cs.id
WHERE cs.id = 1;

-- name: GetSyncSettings :one
SELECT interval_ms, keep_runs, updated_at
FROM sync_settings
WHERE id = 1;

-- name: GetFollowSettings :one
SELECT scan_interval_ms, check_interval_ms, updated_at
FROM follow_settings
WHERE id = 1;

-- name: GetScheduledFetchSettings :one
SELECT interval_ms, window_ms, updated_at
FROM scheduled_fetch_settings
WHERE id = 1;

-- name: GetDanmakuFileSettings :one
SELECT max_files, max_file_mb, max_upload_mb, season_max_files, season_max_upload_mb, updated_at
FROM danmaku_file_settings
WHERE id = 1;

-- name: GetSourceBilibiliSettings :one
SELECT sessdata, requests_per_second, burst, fetch_concurrency, request_timeout_ms, updated_at
FROM source_bilibili_settings
WHERE id = 1;

-- name: GetSourceBahamutSettings :one
SELECT requests_per_second, burst, request_timeout_ms, proxy, updated_at
FROM source_bahamut_settings
WHERE id = 1;

-- name: GetSourceAnimekoSettings :one
SELECT base_url, rate_limit_ms, proxy, updated_at
FROM source_animeko_settings
WHERE id = 1;

-- name: GetSourceDandanplaySettings :one
SELECT app_id, app_secret, with_related, base_url, rate_limit_ms, proxy, updated_at
FROM source_dandanplay_settings
WHERE id = 1;
