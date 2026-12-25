-- name: UpdateSourceBilibiliSettings :one
INSERT INTO source_bilibili_settings (
    id, sessdata, requests_per_second, burst, fetch_concurrency, request_timeout_ms, updated_at
)
VALUES (
    1,
    COALESCE(sqlc.narg('sessdata'), ''),
    @requests_per_second,
    @burst,
    @fetch_concurrency,
    @request_timeout_ms,
    @updated_at
)
ON CONFLICT (id) DO UPDATE
SET sessdata            = COALESCE(sqlc.narg('sessdata'), source_bilibili_settings.sessdata),
    requests_per_second = EXCLUDED.requests_per_second,
    burst               = EXCLUDED.burst,
    fetch_concurrency   = EXCLUDED.fetch_concurrency,
    request_timeout_ms  = EXCLUDED.request_timeout_ms,
    updated_at          = EXCLUDED.updated_at
RETURNING sessdata, requests_per_second, burst, fetch_concurrency, request_timeout_ms;

-- name: UpdateSourceBahamutSettings :one
INSERT INTO source_bahamut_settings (
    id, requests_per_second, burst, request_timeout_ms, proxy, updated_at
)
VALUES (
    1,
    @requests_per_second,
    @burst,
    @request_timeout_ms,
    COALESCE(sqlc.narg('proxy'), ''),
    @updated_at
)
ON CONFLICT (id) DO UPDATE
SET requests_per_second = EXCLUDED.requests_per_second,
    burst               = EXCLUDED.burst,
    request_timeout_ms  = EXCLUDED.request_timeout_ms,
    proxy               = COALESCE(sqlc.narg('proxy'), source_bahamut_settings.proxy),
    updated_at          = EXCLUDED.updated_at
RETURNING requests_per_second, burst, request_timeout_ms, proxy;

-- name: UpdateSourceAnimekoSettings :one
INSERT INTO source_animeko_settings (
    id, base_url, rate_limit_ms, proxy, updated_at
)
VALUES (
    1,
    @base_url,
    @rate_limit_ms,
    COALESCE(sqlc.narg('proxy'), ''),
    @updated_at
)
ON CONFLICT (id) DO UPDATE
SET base_url      = EXCLUDED.base_url,
    rate_limit_ms = EXCLUDED.rate_limit_ms,
    proxy         = COALESCE(sqlc.narg('proxy'), source_animeko_settings.proxy),
    updated_at    = EXCLUDED.updated_at
RETURNING base_url, rate_limit_ms, proxy;

-- name: UpdateSourceDandanplaySettings :one
INSERT INTO source_dandanplay_settings (
    id, app_id, app_secret, with_related, base_url, rate_limit_ms, proxy, updated_at
)
VALUES (
    1,
    COALESCE(sqlc.narg('app_id'), ''),
    COALESCE(sqlc.narg('app_secret'), ''),
    @with_related,
    @base_url,
    @rate_limit_ms,
    COALESCE(sqlc.narg('proxy'), ''),
    @updated_at
)
ON CONFLICT (id) DO UPDATE
SET app_id        = COALESCE(sqlc.narg('app_id'), source_dandanplay_settings.app_id),
    app_secret    = COALESCE(sqlc.narg('app_secret'), source_dandanplay_settings.app_secret),
    with_related  = EXCLUDED.with_related,
    base_url      = EXCLUDED.base_url,
    rate_limit_ms = EXCLUDED.rate_limit_ms,
    proxy         = COALESCE(sqlc.narg('proxy'), source_dandanplay_settings.proxy),
    updated_at    = EXCLUDED.updated_at
RETURNING app_id, app_secret, with_related, base_url, rate_limit_ms, proxy;
