-- +goose Up
-- 1. 将 images 内联进 series，消除孤儿图片与删除/换图多步维护。
ALTER TABLE series
    ADD COLUMN poster_content_type TEXT,
    ADD COLUMN poster_data         BYTEA,
    ADD COLUMN poster_sha256       BYTEA;

UPDATE series s
SET poster_content_type = i.content_type,
    poster_data         = i.data,
    poster_sha256       = i.sha256
FROM images i
WHERE i.id = s.poster_image_id;

UPDATE series
SET poster_tag = ''
WHERE poster_data IS NULL
  AND poster_tag <> '';

ALTER TABLE series
    DROP CONSTRAINT series_poster_image_id_fkey,
    DROP CONSTRAINT series_poster_image_id_key,
    DROP COLUMN poster_image_id,
    ADD CONSTRAINT series_title_check CHECK (btrim(title) <> ''),
    ADD CONSTRAINT series_poster_check CHECK (
        (poster_data IS NULL AND poster_content_type IS NULL AND poster_sha256 IS NULL AND poster_tag = '')
        OR (
            poster_data IS NOT NULL
            AND poster_content_type IS NOT NULL AND poster_content_type <> ''
            AND poster_sha256 IS NOT NULL AND octet_length(poster_sha256) = 32
        )
    );

DROP TABLE images;

-- 2. 清理 file_sets 冗余列（file_count 与未读取的 created_at），由 file_set_files 实时计数。
ALTER TABLE file_sets
    DROP CONSTRAINT file_sets_file_count_check,
    DROP COLUMN file_count,
    DROP COLUMN created_at;

-- 3. 偏移量改为整数毫秒（与 danmaku.time_ms / bindings.max_time_ms 单位统一），并补齐绑定与季绑定约束。
ALTER TABLE bindings
    ADD COLUMN offset_ms INT NOT NULL DEFAULT 0
        CHECK (offset_ms BETWEEN -86400000 AND 86400000);

UPDATE bindings
SET offset_ms = ROUND(("offset" * 1000)::numeric)::int;

ALTER TABLE bindings
    DROP COLUMN "offset",
    ADD CONSTRAINT bindings_danmaku_count_check CHECK (danmaku_count >= 0),
    ADD CONSTRAINT bindings_content_version_check CHECK (content_version >= 0),
    ADD CONSTRAINT bindings_max_time_ms_check CHECK (max_time_ms >= 0);

ALTER TABLE season_bindings
    ADD COLUMN default_offset_ms INT NOT NULL DEFAULT 0
        CHECK (default_offset_ms BETWEEN -86400000 AND 86400000);

UPDATE season_bindings
SET default_offset_ms = ROUND((default_offset * 1000)::numeric)::int;

ALTER TABLE season_bindings
    DROP CONSTRAINT season_bindings_default_offset_check,
    DROP COLUMN default_offset,
    ADD CONSTRAINT season_bindings_episode_patterns_elements_check
        CHECK (array_ndims(episode_patterns) = 1 AND array_position(episode_patterns, NULL) IS NULL);

-- 4. 补齐各表单列值域与状态机约束。
ALTER TABLE danmaku
    ADD CONSTRAINT danmaku_mode_check CHECK (mode IN (1, 4, 5, 6)),
    ADD CONSTRAINT danmaku_source_id_check CHECK (source_id <> '');

ALTER TABLE episodes
    ADD CONSTRAINT episodes_duration_check CHECK (duration IS NULL OR duration >= 0);

ALTER TABLE file_set_files
    ADD CONSTRAINT file_set_files_name_check CHECK (name <> ''),
    ADD CONSTRAINT file_set_files_sha256_check CHECK (octet_length(sha256) = 32),
    ADD CONSTRAINT file_set_files_size_check CHECK (size >= 0 AND size = octet_length(content));

ALTER TABLE binding_remotes
    ADD CONSTRAINT binding_remotes_adapter_check CHECK (adapter <> '');

UPDATE season_binding_collections
SET link = NULL
WHERE link = '';

ALTER TABLE season_binding_collections
    ADD CONSTRAINT season_binding_collections_adapter_check CHECK (adapter <> ''),
    ADD CONSTRAINT season_binding_collections_link_check CHECK (link IS NULL OR link <> '');

ALTER TABLE season_binding_collection_items
    ADD CONSTRAINT season_binding_collection_items_position_check CHECK ("position" >= 1),
    ADD CONSTRAINT season_binding_collection_items_error_pair_check CHECK ((last_error IS NULL) = (last_error_at IS NULL));

ALTER TABLE season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_label_check CHECK (label <> ''),
    ADD CONSTRAINT season_binding_folder_entries_position_check CHECK ("position" >= 1);

ALTER TABLE blocked_words
    ADD CONSTRAINT blocked_words_pattern_check CHECK (pattern <> ''),
    ADD CONSTRAINT blocked_words_dedup_key_check CHECK (dedup_key <> '');

ALTER TABLE sync_runs
    ADD CONSTRAINT sync_runs_counts_check CHECK (
        (total IS NULL OR total >= 0)
        AND done >= 0
        AND created_series >= 0
        AND created_seasons >= 0
        AND created_episodes >= 0
        AND warning_count >= 0
    ),
    ADD CONSTRAINT sync_runs_warnings_check CHECK (
        jsonb_typeof(warnings) = 'array'
        AND warning_count >= jsonb_array_length(warnings)
    ),
    ADD CONSTRAINT sync_runs_state_check CHECK (
        (status = 'running' AND finished_at IS NULL AND error IS NULL)
        OR (status = 'succeeded' AND finished_at IS NOT NULL AND error IS NULL)
        OR (status = 'failed' AND finished_at IS NOT NULL)
        OR (status = 'interrupted' AND error IS NULL)
    );

-- 兼容旧版崩溃残留多条 running 记录：保留最新一条，其余置为 interrupted。
UPDATE sync_runs
SET status = 'interrupted'
WHERE status = 'running'
  AND id <> (SELECT max(id) FROM sync_runs WHERE status = 'running');

CREATE UNIQUE INDEX sync_runs_single_running_idx
    ON sync_runs ((true))
    WHERE status = 'running';

-- 5. 优化索引：反序 TMDB ID 部分唯一索引、槽位部分唯一索引、报错与追更部分索引。
ALTER TABLE series
    DROP CONSTRAINT series_type_tmdb_id_key;

CREATE UNIQUE INDEX series_tmdb_id_type_idx
    ON series (tmdb_id, type)
    WHERE tmdb_id IS NOT NULL;

ALTER TABLE bindings
    DROP CONSTRAINT bindings_season_binding_id_episode_id_key;

CREATE UNIQUE INDEX bindings_season_binding_id_episode_id_idx
    ON bindings (season_binding_id, episode_id)
    WHERE season_binding_id IS NOT NULL;

CREATE INDEX season_binding_collection_items_error_idx
    ON season_binding_collection_items (season_binding_id)
    WHERE last_error IS NOT NULL;

CREATE INDEX season_binding_collections_follow_idx
    ON season_binding_collections (last_checked_at NULLS FIRST, season_binding_id)
    WHERE follow;

-- +goose Down
-- 1. 还原索引。
DROP INDEX season_binding_collections_follow_idx;
DROP INDEX season_binding_collection_items_error_idx;

DROP INDEX bindings_season_binding_id_episode_id_idx;
ALTER TABLE bindings
    ADD CONSTRAINT bindings_season_binding_id_episode_id_key UNIQUE (season_binding_id, episode_id);

DROP INDEX series_tmdb_id_type_idx;
ALTER TABLE series
    ADD CONSTRAINT series_type_tmdb_id_key UNIQUE (type, tmdb_id);

-- 2. 移除单列值域与状态机约束。
DROP INDEX sync_runs_single_running_idx;

ALTER TABLE sync_runs
    DROP CONSTRAINT sync_runs_state_check,
    DROP CONSTRAINT sync_runs_warnings_check,
    DROP CONSTRAINT sync_runs_counts_check;

ALTER TABLE blocked_words
    DROP CONSTRAINT blocked_words_dedup_key_check,
    DROP CONSTRAINT blocked_words_pattern_check;

ALTER TABLE season_binding_folder_entries
    DROP CONSTRAINT season_binding_folder_entries_position_check,
    DROP CONSTRAINT season_binding_folder_entries_label_check;

ALTER TABLE season_binding_collection_items
    DROP CONSTRAINT season_binding_collection_items_error_pair_check,
    DROP CONSTRAINT season_binding_collection_items_position_check;

ALTER TABLE season_binding_collections
    DROP CONSTRAINT season_binding_collections_link_check,
    DROP CONSTRAINT season_binding_collections_adapter_check;

ALTER TABLE binding_remotes
    DROP CONSTRAINT binding_remotes_adapter_check;

ALTER TABLE file_set_files
    DROP CONSTRAINT file_set_files_size_check,
    DROP CONSTRAINT file_set_files_sha256_check,
    DROP CONSTRAINT file_set_files_name_check;

ALTER TABLE episodes
    DROP CONSTRAINT episodes_duration_check;

ALTER TABLE danmaku
    DROP CONSTRAINT danmaku_source_id_check,
    DROP CONSTRAINT danmaku_mode_check;

-- 3. 还原浮点秒偏移列。
ALTER TABLE season_bindings
    ADD COLUMN default_offset DOUBLE PRECISION NOT NULL DEFAULT 0
        CHECK (default_offset >= -86400 AND default_offset <= 86400);

UPDATE season_bindings
SET default_offset = default_offset_ms::double precision / 1000;

ALTER TABLE season_bindings
    DROP CONSTRAINT season_bindings_episode_patterns_elements_check,
    DROP COLUMN default_offset_ms;

ALTER TABLE bindings
    ADD COLUMN "offset" DOUBLE PRECISION NOT NULL DEFAULT 0;

UPDATE bindings
SET "offset" = offset_ms::double precision / 1000;

ALTER TABLE bindings
    DROP CONSTRAINT bindings_max_time_ms_check,
    DROP CONSTRAINT bindings_content_version_check,
    DROP CONSTRAINT bindings_danmaku_count_check,
    DROP COLUMN offset_ms;

-- 4. 还原 file_sets 列并回填 file_count。
ALTER TABLE file_sets
    ADD COLUMN file_count INT         NOT NULL DEFAULT 0 CHECK (file_count >= 0),
    ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT now();

UPDATE file_sets fs
SET file_count = (
    SELECT count(*)::int
    FROM file_set_files fsf
    WHERE fsf.file_set_id = fs.id
);

-- 5. 重建 images 表并将内联海报迁回。
CREATE TABLE images (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    content_type TEXT        NOT NULL,
    data         BYTEA       NOT NULL,
    sha256       BYTEA       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE series
    ADD COLUMN poster_image_id BIGINT;

WITH allocated AS MATERIALIZED (
    SELECT id AS series_id,
           nextval(pg_get_serial_sequence('images', 'id')) AS image_id,
           poster_content_type,
           poster_data,
           poster_sha256
    FROM series
    WHERE poster_data IS NOT NULL
    ORDER BY id
),
ins AS (
    INSERT INTO images (id, content_type, data, sha256)
    OVERRIDING SYSTEM VALUE
    SELECT image_id, poster_content_type, poster_data, poster_sha256
    FROM allocated
)
UPDATE series s
SET poster_image_id = a.image_id
FROM allocated a
WHERE s.id = a.series_id;

ALTER TABLE series
    DROP CONSTRAINT series_poster_check,
    DROP CONSTRAINT series_title_check,
    DROP COLUMN poster_sha256,
    DROP COLUMN poster_data,
    DROP COLUMN poster_content_type,
    ADD CONSTRAINT series_poster_image_id_key UNIQUE (poster_image_id),
    ADD CONSTRAINT series_poster_image_id_fkey FOREIGN KEY (poster_image_id) REFERENCES images (id);
