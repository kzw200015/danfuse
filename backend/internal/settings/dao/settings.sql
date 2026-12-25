-- name: GetAllSettings :one
SELECT
    ch.mode                    AS ch_convert_mode,
    dp.token                   AS dandanplay_token,
    cs.kind                    AS catalog_source_kind,
    jf.url                     AS jellyfin_url,
    jf.public_url              AS jellyfin_public_url,
    jf.api_key                 AS jellyfin_api_key,
    jf.libraries               AS jellyfin_libraries,
    jf.list_timeout_ms         AS jellyfin_list_timeout_ms,
    jf.poster_timeout_ms       AS jellyfin_poster_timeout_ms,
    sy.interval_ms             AS sync_interval_ms,
    sy.keep_runs               AS sync_keep_runs,
    fl.scan_interval_ms        AS follow_scan_interval_ms,
    fl.check_interval_ms       AS follow_check_interval_ms,
    sf.interval_ms             AS scheduled_fetch_interval_ms,
    sf.window_ms               AS scheduled_fetch_window_ms,
    df.max_files               AS danmaku_file_max_files,
    df.max_file_mb             AS danmaku_file_max_file_mb,
    df.max_upload_mb           AS danmaku_file_max_upload_mb,
    df.season_max_files        AS danmaku_file_season_max_files,
    df.season_max_upload_mb    AS danmaku_file_season_max_upload_mb,
    bi.sessdata                AS bilibili_sessdata,
    bi.requests_per_second     AS bilibili_requests_per_second,
    bi.burst                   AS bilibili_burst,
    bi.fetch_concurrency       AS bilibili_fetch_concurrency,
    bi.request_timeout_ms      AS bilibili_request_timeout_ms,
    ba.requests_per_second     AS bahamut_requests_per_second,
    ba.burst                   AS bahamut_burst,
    ba.request_timeout_ms      AS bahamut_request_timeout_ms,
    ba.proxy                   AS bahamut_proxy,
    an.base_url                AS animeko_base_url,
    an.rate_limit_ms           AS animeko_rate_limit_ms,
    an.proxy                   AS animeko_proxy,
    dd.app_id                  AS dandanplay_source_app_id,
    dd.app_secret              AS dandanplay_source_app_secret,
    dd.with_related            AS dandanplay_source_with_related,
    dd.base_url                AS dandanplay_source_base_url,
    dd.rate_limit_ms           AS dandanplay_source_rate_limit_ms,
    dd.proxy                   AS dandanplay_source_proxy
FROM ch_convert_settings ch
CROSS JOIN dandanplay_settings dp
CROSS JOIN catalog_source_settings cs
LEFT JOIN catalog_source_jellyfin_settings jf
       ON jf.catalog_source_id = cs.id
CROSS JOIN sync_settings sy
CROSS JOIN follow_settings fl
CROSS JOIN scheduled_fetch_settings sf
CROSS JOIN danmaku_file_settings df
CROSS JOIN source_bilibili_settings bi
CROSS JOIN source_bahamut_settings ba
CROSS JOIN source_animeko_settings an
CROSS JOIN source_dandanplay_settings dd
WHERE ch.id = 1
  AND dp.id = 1
  AND cs.id = 1
  AND sy.id = 1
  AND fl.id = 1
  AND sf.id = 1
  AND df.id = 1
  AND bi.id = 1
  AND ba.id = 1
  AND an.id = 1
  AND dd.id = 1;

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
