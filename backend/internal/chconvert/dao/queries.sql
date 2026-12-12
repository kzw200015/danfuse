-- name: GetChConvertMode :one
SELECT mode
FROM ch_convert_settings
WHERE id = 1;

-- name: SetChConvertMode :one
INSERT INTO ch_convert_settings (id, mode, updated_at)
VALUES (1, $1, $2)
ON CONFLICT (id) DO UPDATE
SET mode       = EXCLUDED.mode,
    updated_at = EXCLUDED.updated_at
RETURNING mode;
