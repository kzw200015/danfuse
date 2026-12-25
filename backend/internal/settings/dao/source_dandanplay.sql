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
