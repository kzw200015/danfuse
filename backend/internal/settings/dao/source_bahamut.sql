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
