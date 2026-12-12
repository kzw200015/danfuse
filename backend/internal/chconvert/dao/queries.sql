-- name: GetDefaultChConvert :one
SELECT default_mode
FROM ch_convert_settings
WHERE id = 1;

-- name: SetDefaultChConvert :one
INSERT INTO ch_convert_settings (id, default_mode, updated_at)
VALUES (1, $1, $2)
ON CONFLICT (id) DO UPDATE
SET default_mode = EXCLUDED.default_mode,
    updated_at   = EXCLUDED.updated_at
RETURNING default_mode;
