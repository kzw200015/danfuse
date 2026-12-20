-- name: InsertSeasonBinding :one
-- 合集的季绑定主表行。同一季可以多次绑定同一个合集。
INSERT INTO season_bindings (season_id, kind, title, mapping_from, mapping_to, episode_patterns, default_offset_ms)
VALUES (@season_id, 'collection', @title, @mapping_from::int, @mapping_to::int, @episode_patterns::text[], @default_offset_ms::int)
RETURNING id;

-- name: InsertSeasonBindingCollection :exec
-- 合集的季绑定子表行；link 空串由调用方规整为 NULL。
INSERT INTO season_binding_collections (season_binding_id, kind, adapter, ref, link, numbered_by_rule, finished, follow)
VALUES (@season_binding_id, 'collection', @adapter::text, @ref::jsonb, sqlc.narg(link)::text, @numbered_by_rule::boolean, @finished::boolean, @follow::boolean);

-- name: UpsertSeasonBindingItems :exec
-- 写入一次列出的结果，各数组按下标一一对应，ref 是 JSON 文本。number 是平台给的集号，为 -1 时存为 null
-- （按规则编号的合集、平台没给出整数集号的条目）；bangumi_episode_id 为 -1 时存为 null。
-- 按 (季绑定, 弹幕源) upsert：已有的条目更新位置、集号、标签与 Bangumi 剧集 ID，
-- 上次失败的原因保留。调用方保证 ref 不重复。同 InsertDanmaku，SELECT 列表里的多个 unnest 同步展开。
INSERT INTO season_binding_collection_items (season_binding_id, ref, "position", number, label, bangumi_episode_id)
SELECT @season_binding_id::bigint,
       unnest(@refs::text[])::jsonb,
       unnest(@positions::int[]),
       nullif(unnest(@numbers::int[]), -1),
       unnest(@labels::text[]),
       nullif(unnest(@bangumi_episode_ids::bigint[]), -1)
ON CONFLICT (season_binding_id, ref) DO UPDATE
SET "position"         = excluded."position",
    number             = excluded.number,
    label              = excluded.label,
    bangumi_episode_id = excluded.bangumi_episode_id
WHERE (season_binding_collection_items."position", season_binding_collection_items.number, season_binding_collection_items.label, season_binding_collection_items.bangumi_episode_id)
   IS DISTINCT FROM (excluded."position", excluded.number, excluded.label, excluded.bangumi_episode_id);

-- name: DeleteStaleSeasonBindingItems :exec
-- 删掉合集里已经没有的条目。refs 是这次列出的全部 ref（JSON 文本），按 jsonb 比较。
DELETE FROM season_binding_collection_items i
WHERE i.season_binding_id = @season_binding_id
  AND NOT EXISTS (SELECT 1 FROM unnest(@refs::text[]) AS r (ref) WHERE r.ref::jsonb = i.ref);

-- name: RecordCollectionListed :one
-- 一次列出成功（调用方已持季绑定咨询锁）：更新合集标题，恢复为正常、清掉错误并更新是否按集号规则编号，
-- 返回更新后的季绑定主表行；季绑定已被删除时没有行。
WITH updated_sb AS (
    UPDATE season_bindings
    SET title = @title
    WHERE id = @id
    RETURNING *
),
updated_col AS (
    UPDATE season_binding_collections
    SET status           = 'active',
        last_error       = NULL,
        retry_after      = NULL,
        numbered_by_rule = @numbered_by_rule::boolean,
        finished         = @finished::boolean
    WHERE season_binding_id = (SELECT id FROM updated_sb)
    RETURNING season_binding_id
)
SELECT updated_sb.*
FROM updated_sb
JOIN updated_col ON updated_col.season_binding_id = updated_sb.id;

-- name: SaveCollectionForm :exec
-- 保存合集的季绑定表单并记录本次列出结果（调用方已锁住季绑定）：
-- 一步更新主表的标题、集号对应、集号规则，以及子表的适配器、ref、链接、是否按规则编号、状态；
-- 换成另一个合集（适配器或 ref 变了）时清掉上次检查时间，追更按从没检查过算。
WITH updated_sb AS (
    UPDATE season_bindings
    SET title            = @title,
        mapping_from     = @mapping_from::int,
        mapping_to       = @mapping_to::int,
        episode_patterns = @episode_patterns::text[]
    WHERE id = @id
)
UPDATE season_binding_collections
SET adapter          = @adapter::text,
    ref              = @ref::jsonb,
    link             = sqlc.narg(link)::text,
    numbered_by_rule = @numbered_by_rule::boolean,
    finished         = @finished::boolean,
    status           = 'active',
    last_error       = NULL,
    retry_after      = NULL,
    last_checked_at  = CASE WHEN adapter = @adapter::text AND ref = @ref::jsonb THEN last_checked_at END
WHERE season_binding_id = @id;
