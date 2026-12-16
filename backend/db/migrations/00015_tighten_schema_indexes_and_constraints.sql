-- +goose Up
-- 1. danmaku 补充按 (binding_id, time_ms) 的有序索引，支撑弹幕游标分页与导出有序读取，
--    配合 PostgreSQL Incremental Sort 避免将 platform/source_id 文本列冗余进二级索引。
CREATE INDEX danmaku_binding_id_time_ms_idx ON danmaku (binding_id, time_ms);

-- 2. binding_remotes 在首次拉取成功后才写入，拉取时间与尝试拉取时间业务上恒不为空；
--    先于删除 binding_remotes.created_at 执行回填。
UPDATE binding_remotes
SET last_fetched_at    = COALESCE(last_fetched_at, created_at),
    fetch_attempted_at = COALESCE(fetch_attempted_at, last_fetched_at, created_at)
WHERE last_fetched_at IS NULL OR fetch_attempted_at IS NULL;

ALTER TABLE binding_remotes
    ALTER COLUMN last_fetched_at SET NOT NULL,
    ALTER COLUMN fetch_attempted_at SET NOT NULL;

-- 3. 消除 binding_remotes.created_at 与 bindings.created_at 的跨表冗余，改由 bindings 部分索引支撑定时拉取窗口扫描。
CREATE INDEX bindings_remote_created_at_idx ON bindings (created_at) WHERE kind = 'remote';

DROP INDEX binding_remotes_created_at_idx;

ALTER TABLE binding_remotes
    DROP COLUMN created_at;

-- 4. 与 bindings.kind 对称，去掉 season_bindings.kind 的隐式默认值，插入时必须显式指定。
ALTER TABLE season_bindings
    ALTER COLUMN kind DROP DEFAULT;

-- +goose Down
ALTER TABLE season_bindings
    ALTER COLUMN kind SET DEFAULT 'collection';

ALTER TABLE binding_remotes
    ADD COLUMN created_at TIMESTAMPTZ;

UPDATE binding_remotes br
SET created_at = b.created_at
FROM bindings b
WHERE b.id = br.binding_id;

ALTER TABLE binding_remotes
    ALTER COLUMN created_at SET NOT NULL;

CREATE INDEX binding_remotes_created_at_idx ON binding_remotes (created_at);

DROP INDEX bindings_remote_created_at_idx;

ALTER TABLE binding_remotes
    ALTER COLUMN fetch_attempted_at DROP NOT NULL,
    ALTER COLUMN last_fetched_at DROP NOT NULL;

DROP INDEX danmaku_binding_id_time_ms_idx;
