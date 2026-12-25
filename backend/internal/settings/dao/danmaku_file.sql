-- name: UpdateDanmakuFileSettings :exec
INSERT INTO danmaku_file_settings (
    id, max_files, max_file_mb, max_upload_mb, season_max_files, season_max_upload_mb, updated_at
)
VALUES (
    1, @max_files, @max_file_mb, @max_upload_mb, @season_max_files, @season_max_upload_mb, @updated_at
)
ON CONFLICT (id) DO UPDATE
SET max_files            = EXCLUDED.max_files,
    max_file_mb          = EXCLUDED.max_file_mb,
    max_upload_mb        = EXCLUDED.max_upload_mb,
    season_max_files     = EXCLUDED.season_max_files,
    season_max_upload_mb = EXCLUDED.season_max_upload_mb,
    updated_at           = EXCLUDED.updated_at;
