-- +goose Up
-- 拆分 bindings / season_bindings 子表、引入统一文件集 file_sets / file_set_files、
-- 升级 danmaku 为 (binding_id, platform, source_id) 文本主键。

-- 1. 创建文件集表与文件集文件表。
CREATE TABLE file_sets (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    file_count INT         NOT NULL DEFAULT 0 CHECK (file_count >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE file_set_files (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    file_set_id BIGINT      NOT NULL REFERENCES file_sets (id) ON DELETE CASCADE,
    name        TEXT        NOT NULL,
    sha256      BYTEA       NOT NULL,
    size        INT         NOT NULL,
    content     BYTEA       NOT NULL,
    uploaded_at TIMESTAMPTZ,
    UNIQUE (file_set_id, sha256)
);

-- 2. 调整 bindings 主表约束与索引，迁移 kind = 'link' -> 'remote'。
DROP INDEX bindings_link_created_at_idx;

ALTER TABLE bindings
    DROP CONSTRAINT bindings_entry_id_check,
    DROP CONSTRAINT bindings_entry_id_fkey,
    DROP CONSTRAINT bindings_file_fetch_attempted_check,
    DROP CONSTRAINT bindings_kind_columns_check,
    DROP CONSTRAINT bindings_kind_check,
    DROP CONSTRAINT bindings_status_check,
    DROP CONSTRAINT bindings_episode_id_adapter_ref_key,
    ALTER COLUMN kind DROP DEFAULT;

UPDATE bindings
SET kind = 'remote'
WHERE kind = 'link';

ALTER TABLE bindings
    ADD CONSTRAINT bindings_kind_check CHECK (kind IN ('remote', 'file')),
    ADD CONSTRAINT bindings_id_kind_key UNIQUE (id, kind),
    ADD CONSTRAINT bindings_id_episode_id_kind_key UNIQUE (id, episode_id, kind);

CREATE INDEX bindings_episode_id_idx ON bindings (episode_id);

-- 3. 创建绑定子表：binding_remotes 与 binding_file_sources。
CREATE TABLE binding_remotes (
    binding_id         BIGINT      PRIMARY KEY,
    episode_id         BIGINT      NOT NULL,
    kind               TEXT        NOT NULL DEFAULT 'remote' CHECK (kind = 'remote'),
    adapter            TEXT        NOT NULL,
    ref                JSONB       NOT NULL,
    duration           INT         CHECK (duration IS NULL OR duration >= 0),
    status             TEXT        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'dead')),
    last_fetched_at    TIMESTAMPTZ,
    fetch_attempted_at TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL,
    UNIQUE (episode_id, adapter, ref),
    FOREIGN KEY (binding_id, episode_id, kind) REFERENCES bindings (id, episode_id, kind) ON DELETE CASCADE
);

CREATE INDEX binding_remotes_created_at_idx ON binding_remotes (created_at);

CREATE TABLE binding_file_sources (
    binding_id  BIGINT PRIMARY KEY,
    kind        TEXT   NOT NULL DEFAULT 'file' CHECK (kind = 'file'),
    file_set_id BIGINT NOT NULL REFERENCES file_sets (id) ON DELETE RESTRICT,
    FOREIGN KEY (binding_id, kind) REFERENCES bindings (id, kind) ON DELETE CASCADE
);

CREATE INDEX binding_file_sources_file_set_id_idx ON binding_file_sources (file_set_id);

-- 4. 迁移远端绑定与独立文件绑定（entry_id IS NULL）。
INSERT INTO binding_remotes (
    binding_id, episode_id, kind, adapter, ref, duration, status, last_fetched_at, fetch_attempted_at, created_at
)
SELECT id, episode_id, 'remote', adapter, ref, duration, status, last_fetched_at, fetch_attempted_at, created_at
FROM bindings
WHERE kind = 'remote';

WITH allocated AS MATERIALIZED (
    SELECT b.id AS binding_id,
           nextval(pg_get_serial_sequence('file_sets', 'id')) AS file_set_id,
           b.created_at
    FROM bindings b
    WHERE b.kind = 'file'
      AND b.entry_id IS NULL
    ORDER BY b.id
),
ins_fs AS (
    INSERT INTO file_sets (id, file_count, created_at)
    OVERRIDING SYSTEM VALUE
    SELECT file_set_id, 0, created_at
    FROM allocated
)
INSERT INTO binding_file_sources (binding_id, kind, file_set_id)
SELECT binding_id, 'file', file_set_id
FROM allocated;

INSERT INTO file_set_files (file_set_id, name, sha256, size, content, uploaded_at)
SELECT bfs.file_set_id, f.name, f.sha256, f.size, f.content, f.uploaded_at
FROM binding_files f
JOIN binding_file_sources bfs ON bfs.binding_id = f.binding_id
ORDER BY f.id;

-- 5. 调整 season_bindings 并创建季绑定子表。
ALTER TABLE season_bindings
    DROP CONSTRAINT season_bindings_kind_columns_check,
    DROP CONSTRAINT season_bindings_status_check,
    ADD CONSTRAINT season_bindings_id_kind_key UNIQUE (id, kind);

CREATE TABLE season_binding_collections (
    season_binding_id BIGINT  PRIMARY KEY,
    kind              TEXT    NOT NULL DEFAULT 'collection' CHECK (kind = 'collection'),
    adapter           TEXT    NOT NULL,
    ref               JSONB   NOT NULL,
    link              TEXT,
    numbered_by_rule  BOOLEAN NOT NULL,
    follow            BOOLEAN NOT NULL DEFAULT true,
    status            TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'dead')),
    last_error        TEXT,
    last_checked_at   TIMESTAMPTZ,
    FOREIGN KEY (season_binding_id, kind) REFERENCES season_bindings (id, kind) ON DELETE CASCADE
);

CREATE TABLE season_binding_collection_items (
    season_binding_id BIGINT      NOT NULL REFERENCES season_binding_collections (season_binding_id) ON DELETE CASCADE,
    ref               JSONB       NOT NULL,
    "position"        INT         NOT NULL,
    number            INT,
    label             TEXT        NOT NULL,
    last_error        TEXT,
    last_error_at     TIMESTAMPTZ,
    PRIMARY KEY (season_binding_id, ref)
);

CREATE TABLE season_binding_folder_entries (
    id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    season_binding_id BIGINT NOT NULL,
    kind              TEXT   NOT NULL DEFAULT 'folder' CHECK (kind = 'folder'),
    label             TEXT   NOT NULL,
    "position"        INT    NOT NULL,
    file_set_id       BIGINT NOT NULL UNIQUE REFERENCES file_sets (id) ON DELETE RESTRICT,
    UNIQUE (season_binding_id, label),
    FOREIGN KEY (season_binding_id, kind) REFERENCES season_bindings (id, kind) ON DELETE CASCADE
);

-- 6. 迁移合集季绑定、文件夹条目、条目文件、回填 file_count，以及迁移槽位文件绑定（entry_id IS NOT NULL）。
INSERT INTO season_binding_collections (
    season_binding_id, kind, adapter, ref, link, numbered_by_rule, follow, status, last_error, last_checked_at
)
SELECT id, 'collection', adapter, ref, link, numbered_by_rule, follow, status, last_error, last_checked_at
FROM season_bindings
WHERE kind = 'collection';

INSERT INTO season_binding_collection_items (
    season_binding_id, ref, "position", number, label, last_error, last_error_at
)
SELECT season_binding_id, ref, "position", number, label, last_error, last_error_at
FROM season_binding_items;

WITH allocated AS MATERIALIZED (
    SELECT e.id AS entry_id,
           e.season_binding_id,
           e.label,
           e."position",
           nextval(pg_get_serial_sequence('file_sets', 'id')) AS file_set_id,
           sb.created_at
    FROM season_binding_entries e
    JOIN season_bindings sb ON sb.id = e.season_binding_id
    ORDER BY e.id
),
ins_fs AS (
    INSERT INTO file_sets (id, file_count, created_at)
    OVERRIDING SYSTEM VALUE
    SELECT file_set_id, 0, created_at
    FROM allocated
)
INSERT INTO season_binding_folder_entries (id, season_binding_id, kind, label, "position", file_set_id)
OVERRIDING SYSTEM VALUE
SELECT entry_id, season_binding_id, 'folder', label, "position", file_set_id
FROM allocated;

SELECT setval(
    pg_get_serial_sequence('season_binding_folder_entries', 'id'),
    COALESCE((SELECT max(id) FROM season_binding_folder_entries), 1),
    EXISTS (SELECT 1 FROM season_binding_folder_entries)
);

INSERT INTO file_set_files (file_set_id, name, sha256, size, content, uploaded_at)
SELECT fe.file_set_id, f.name, f.sha256, f.size, f.content, NULL
FROM season_binding_entry_files f
JOIN season_binding_folder_entries fe ON fe.id = f.entry_id
ORDER BY f.id;

UPDATE file_sets fs
SET file_count = (
    SELECT count(*)::int
    FROM file_set_files fsf
    WHERE fsf.file_set_id = fs.id
);

INSERT INTO binding_file_sources (binding_id, kind, file_set_id)
SELECT b.id, 'file', fe.file_set_id
FROM bindings b
JOIN season_binding_folder_entries fe ON fe.id = b.entry_id
WHERE b.kind = 'file'
  AND b.entry_id IS NOT NULL;

-- 7. 升级 danmaku 表：新增 platform 列并将 source_id 转为文本。
ALTER TABLE danmaku
    ADD COLUMN platform TEXT NOT NULL DEFAULT '';

UPDATE danmaku d
SET platform = 'bilibili'
FROM binding_remotes br
WHERE br.binding_id = d.binding_id
  AND br.adapter = 'bilibili';

ALTER TABLE danmaku
    DROP CONSTRAINT danmaku_pkey,
    ALTER COLUMN source_id TYPE TEXT USING source_id::text,
    ADD CONSTRAINT danmaku_pkey PRIMARY KEY (binding_id, platform, source_id);

-- 8. 删除旧附表与主表冗余列。
DROP TABLE binding_files;
DROP TABLE season_binding_entry_files;
DROP TABLE season_binding_entries;
DROP TABLE season_binding_items;

ALTER TABLE bindings
    DROP COLUMN adapter,
    DROP COLUMN ref,
    DROP COLUMN duration,
    DROP COLUMN status,
    DROP COLUMN last_fetched_at,
    DROP COLUMN fetch_attempted_at,
    DROP COLUMN file_count,
    DROP COLUMN entry_id;

ALTER TABLE season_bindings
    DROP COLUMN adapter,
    DROP COLUMN ref,
    DROP COLUMN link,
    DROP COLUMN numbered_by_rule,
    DROP COLUMN follow,
    DROP COLUMN status,
    DROP COLUMN last_error,
    DROP COLUMN last_checked_at;

-- +goose Down
-- 1. 重建旧附表，并为 bindings 与 season_bindings 补回旧列。
CREATE TABLE binding_files (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    binding_id  BIGINT      NOT NULL REFERENCES bindings (id) ON DELETE CASCADE,
    name        TEXT        NOT NULL,
    sha256      BYTEA       NOT NULL,
    size        INT         NOT NULL,
    content     BYTEA       NOT NULL,
    uploaded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (binding_id, sha256)
);

ALTER TABLE bindings
    ADD COLUMN adapter TEXT,
    ADD COLUMN ref JSONB,
    ADD COLUMN status TEXT NOT NULL DEFAULT 'active',
    ADD COLUMN duration INT,
    ADD COLUMN last_fetched_at TIMESTAMPTZ,
    ADD COLUMN file_count INT NOT NULL DEFAULT 0,
    ADD COLUMN fetch_attempted_at TIMESTAMPTZ,
    ADD COLUMN entry_id BIGINT;

ALTER TABLE season_bindings
    ADD COLUMN adapter TEXT,
    ADD COLUMN ref JSONB,
    ADD COLUMN follow BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN status TEXT NOT NULL DEFAULT 'active',
    ADD COLUMN last_error TEXT,
    ADD COLUMN last_checked_at TIMESTAMPTZ,
    ADD COLUMN numbered_by_rule BOOLEAN,
    ADD COLUMN link TEXT;

UPDATE season_bindings sb
SET adapter          = sbc.adapter,
    ref              = sbc.ref,
    link             = COALESCE(sbc.link, ''),
    numbered_by_rule = sbc.numbered_by_rule,
    follow           = sbc.follow,
    status           = sbc.status,
    last_error       = sbc.last_error,
    last_checked_at  = sbc.last_checked_at
FROM season_binding_collections sbc
WHERE sbc.season_binding_id = sb.id;

UPDATE season_bindings
SET follow = false
WHERE kind = 'folder';

CREATE TABLE season_binding_entries (
    id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    season_binding_id BIGINT NOT NULL REFERENCES season_bindings (id) ON DELETE CASCADE,
    label             TEXT   NOT NULL,
    "position"        INT    NOT NULL,
    UNIQUE (season_binding_id, label),
    UNIQUE (id, season_binding_id)
);

CREATE TABLE season_binding_entry_files (
    id       BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    entry_id BIGINT NOT NULL REFERENCES season_binding_entries (id) ON DELETE CASCADE,
    name     TEXT   NOT NULL,
    sha256   BYTEA  NOT NULL,
    size     INT    NOT NULL,
    content  BYTEA  NOT NULL,
    UNIQUE (entry_id, sha256)
);

CREATE TABLE season_binding_items (
    season_binding_id BIGINT      NOT NULL REFERENCES season_bindings (id) ON DELETE CASCADE,
    ref               JSONB       NOT NULL,
    "position"        INT         NOT NULL,
    number            INT,
    label             TEXT        NOT NULL,
    last_error        TEXT,
    last_error_at     TIMESTAMPTZ,
    PRIMARY KEY (season_binding_id, ref)
);

INSERT INTO season_binding_entries (id, season_binding_id, label, "position")
OVERRIDING SYSTEM VALUE
SELECT id, season_binding_id, label, "position"
FROM season_binding_folder_entries
ORDER BY id;

SELECT setval(
    pg_get_serial_sequence('season_binding_entries', 'id'),
    COALESCE((SELECT max(id) FROM season_binding_entries), 1),
    EXISTS (SELECT 1 FROM season_binding_entries)
);

INSERT INTO season_binding_entry_files (entry_id, name, sha256, size, content)
SELECT fe.id, fsf.name, fsf.sha256, fsf.size, fsf.content
FROM season_binding_folder_entries fe
JOIN file_set_files fsf ON fsf.file_set_id = fe.file_set_id
ORDER BY fsf.id;

INSERT INTO season_binding_items (season_binding_id, ref, "position", number, label, last_error, last_error_at)
SELECT season_binding_id, ref, "position", number, label, last_error, last_error_at
FROM season_binding_collection_items;

-- 2. 将绑定与文件数据迁回旧表与旧列。
UPDATE bindings b
SET adapter            = br.adapter,
    ref                = br.ref,
    duration           = COALESCE(br.duration, 0),
    status             = br.status,
    last_fetched_at    = br.last_fetched_at,
    fetch_attempted_at = br.fetch_attempted_at
FROM binding_remotes br
WHERE br.binding_id = b.id;

INSERT INTO binding_files (binding_id, name, sha256, size, content, uploaded_at)
SELECT bfs.binding_id, fsf.name, fsf.sha256, fsf.size, fsf.content, COALESCE(fsf.uploaded_at, now())
FROM binding_file_sources bfs
JOIN bindings b ON b.id = bfs.binding_id
JOIN file_set_files fsf ON fsf.file_set_id = bfs.file_set_id
WHERE b.season_binding_id IS NULL
ORDER BY fsf.id;

UPDATE bindings b
SET file_count = (SELECT count(*)::int FROM binding_files bf WHERE bf.binding_id = b.id)
WHERE b.kind = 'file'
  AND b.season_binding_id IS NULL;

UPDATE bindings b
SET entry_id = fe.id
FROM binding_file_sources bfs
JOIN season_binding_folder_entries fe ON fe.file_set_id = bfs.file_set_id
WHERE bfs.binding_id = b.id
  AND b.kind = 'file'
  AND b.season_binding_id IS NOT NULL
  AND fe.season_binding_id = b.season_binding_id;

-- 3. 还原 danmaku 表。
ALTER TABLE danmaku
    DROP CONSTRAINT danmaku_pkey,
    ALTER COLUMN source_id TYPE BIGINT USING source_id::bigint,
    ADD CONSTRAINT danmaku_pkey PRIMARY KEY (binding_id, source_id),
    DROP COLUMN platform;

-- 4. 删除 7 张新表（先于修改 bindings.kind 以解除外键约束）。
DROP TABLE binding_file_sources;
DROP TABLE binding_remotes;
DROP TABLE season_binding_folder_entries;
DROP TABLE season_binding_collection_items;
DROP TABLE season_binding_collections;
DROP TABLE file_set_files;
DROP TABLE file_sets;

-- 5. 还原 bindings 与 season_bindings 的旧约束和索引。
DROP INDEX bindings_episode_id_idx;

ALTER TABLE bindings
    DROP CONSTRAINT bindings_id_episode_id_kind_key,
    DROP CONSTRAINT bindings_id_kind_key,
    DROP CONSTRAINT bindings_kind_check;

UPDATE bindings
SET kind = 'link'
WHERE kind = 'remote';

ALTER TABLE bindings
    ALTER COLUMN kind SET DEFAULT 'link',
    ADD CONSTRAINT bindings_episode_id_adapter_ref_key UNIQUE (episode_id, adapter, ref),
    ADD CONSTRAINT bindings_entry_id_check CHECK (
        (kind = 'link' AND entry_id IS NULL)
        OR (kind = 'file' AND (season_binding_id IS NULL) = (entry_id IS NULL))
    ),
    ADD CONSTRAINT bindings_file_fetch_attempted_check CHECK (kind = 'link' OR fetch_attempted_at IS NULL),
    ADD CONSTRAINT bindings_kind_check CHECK (kind IN ('link', 'file')),
    ADD CONSTRAINT bindings_kind_columns_check CHECK (
        (kind = 'link' AND adapter IS NOT NULL AND ref IS NOT NULL AND duration IS NOT NULL AND file_count = 0)
        OR (kind = 'file' AND adapter IS NULL AND ref IS NULL AND duration IS NULL AND status = 'active' AND last_fetched_at IS NULL)
    ),
    ADD CONSTRAINT bindings_status_check CHECK (status IN ('active', 'dead')),
    ADD CONSTRAINT bindings_entry_id_fkey FOREIGN KEY (entry_id, season_binding_id) REFERENCES season_binding_entries (id, season_binding_id) ON DELETE CASCADE;

CREATE INDEX bindings_link_created_at_idx ON bindings (created_at) WHERE kind = 'link';

ALTER TABLE season_bindings
    DROP CONSTRAINT season_bindings_id_kind_key,
    ADD CONSTRAINT season_bindings_kind_columns_check CHECK (
        (kind = 'collection' AND adapter IS NOT NULL AND ref IS NOT NULL AND link IS NOT NULL AND numbered_by_rule IS NOT NULL)
        OR (kind = 'folder' AND adapter IS NULL AND ref IS NULL AND link IS NULL AND numbered_by_rule IS NULL AND NOT follow AND status = 'active' AND last_checked_at IS NULL AND last_error IS NULL)
    ),
    ADD CONSTRAINT season_bindings_status_check CHECK (status IN ('active', 'dead'));
