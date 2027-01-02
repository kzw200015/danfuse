-- +goose Up
-- 旧版把因同源 ID 冲突而跳过的弹幕也计入了最晚时间。按绑定走时间索引，只改有偏差的行。
WITH actual AS MATERIALIZED (
    SELECT b.id, GREATEST(0, (SELECT max(d.time_ms) FROM danmaku d WHERE d.binding_id = b.id)) AS latest
    FROM bindings b
)
UPDATE bindings b
SET max_time_ms = a.latest
FROM actual a
WHERE b.id = a.id AND b.max_time_ms <> a.latest;

-- 将按集取绑定与远端子表的复合外键共用一个索引，集内按 id 排序。
-- PostgreSQL 对相同列的不同排列都可选作外键目标，重建外键前必须先移除旧唯一键。
ALTER TABLE binding_remotes DROP CONSTRAINT binding_remotes_binding_id_episode_id_kind_fkey;
ALTER TABLE bindings
    DROP CONSTRAINT bindings_id_episode_id_kind_key,
    ADD CONSTRAINT bindings_episode_id_id_kind_key UNIQUE (episode_id, id, kind);
ALTER TABLE binding_remotes
    ADD CONSTRAINT binding_remotes_episode_id_binding_id_kind_fkey
        FOREIGN KEY (episode_id, binding_id, kind) REFERENCES bindings (episode_id, id, kind) ON DELETE CASCADE;
DROP INDEX bindings_episode_id_idx;

-- 追更按季判断上次检查后是否新增了集。
CREATE INDEX episodes_season_id_created_at_idx ON episodes (season_id, created_at);

-- 批量重排时允许同一条语句内交换位置，语句结束时位置必须唯一。
ALTER TABLE season_binding_collection_items
    ADD CONSTRAINT season_binding_collection_items_position_key
        UNIQUE (season_binding_id, "position") DEFERRABLE INITIALLY IMMEDIATE;
ALTER TABLE season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_position_key
        UNIQUE (season_binding_id, "position") DEFERRABLE INITIALLY IMMEDIATE;

-- +goose Down
-- 回滚表结构时保留已修正的最晚弹幕时间。
ALTER TABLE season_binding_folder_entries DROP CONSTRAINT season_binding_folder_entries_position_key;
ALTER TABLE season_binding_collection_items DROP CONSTRAINT season_binding_collection_items_position_key;
DROP INDEX episodes_season_id_created_at_idx;

CREATE INDEX bindings_episode_id_idx ON bindings (episode_id);
ALTER TABLE binding_remotes DROP CONSTRAINT binding_remotes_episode_id_binding_id_kind_fkey;
ALTER TABLE bindings
    DROP CONSTRAINT bindings_episode_id_id_kind_key,
    ADD CONSTRAINT bindings_id_episode_id_kind_key UNIQUE (id, episode_id, kind);
ALTER TABLE binding_remotes
    ADD CONSTRAINT binding_remotes_binding_id_episode_id_kind_fkey
        FOREIGN KEY (binding_id, episode_id, kind) REFERENCES bindings (id, episode_id, kind) ON DELETE CASCADE;
