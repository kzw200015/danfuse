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
