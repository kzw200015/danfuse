-- name: UpdateChConvertSettings :exec
INSERT INTO ch_convert_settings (id, mode, updated_at)
VALUES (1, @mode, @updated_at)
ON CONFLICT (id) DO UPDATE
SET mode       = EXCLUDED.mode,
    updated_at = EXCLUDED.updated_at;
