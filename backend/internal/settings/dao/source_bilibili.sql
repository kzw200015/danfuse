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
