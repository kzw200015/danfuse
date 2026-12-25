-- name: UpdateDandanplaySettings :exec
INSERT INTO dandanplay_settings (id, token, updated_at)
VALUES (1, @token, @updated_at)
ON CONFLICT (id) DO UPDATE
SET token      = EXCLUDED.token,
    updated_at = EXCLUDED.updated_at;
