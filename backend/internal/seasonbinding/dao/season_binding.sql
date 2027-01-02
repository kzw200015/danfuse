-- name: GetSeasonMeta :one
-- 预览或创建季绑定前确认这一季存在、读取季号与所属剧类型（电影不允许创建或新建预览季绑定）。不存在时没有行。
SELECT se.number,
       sr.type AS series_type
FROM seasons se
JOIN series sr ON sr.id = se.series_id
WHERE se.id = $1;

-- name: GetSeasonBindingRow :one
-- 在已持季绑定咨询锁的事务内读取季绑定最新行。季绑定已被删除时没有行。
SELECT *
FROM season_bindings
WHERE id = $1;

-- name: GetSeasonBinding :one
-- 季绑定连同所属季号与合集子表信息（LEFT JOIN）。不存在时没有行。
SELECT sqlc.embed(sb),
       se.number AS season_number,
       sbc.adapter,
       sbc.ref,
       sbc.link,
       sbc.numbered_by_rule,
       sbc.finished,
       sbc.follow,
       sbc.status,
       sbc.last_error,
       sbc.last_checked_at
FROM season_bindings sb
JOIN seasons se ON se.id = sb.season_id
LEFT JOIN season_binding_collections sbc ON sbc.season_binding_id = sb.id
WHERE sb.id = $1;

-- name: GetSeasonBindingSummary :one
-- 季绑定的 JSON：连同合集子表信息、它建出的绑定数、文件夹条目数（合集为 0），以及是否正在补建、是否正在批量重新拉取
-- （有没有没过期的、按季绑定的租约，见 locks.LeaseSeasonBackfill / locks.LeaseSeasonBindingRefetch）。不存在时没有行。
SELECT sqlc.embed(sb),
       sbc.adapter,
       sbc.ref,
       sbc.link,
       sbc.numbered_by_rule,
       sbc.finished,
       sbc.follow,
       sbc.status,
       sbc.last_error,
       sbc.last_checked_at,
       (SELECT count(*) FROM bindings b WHERE b.season_binding_id = sb.id)::int                                   AS binding_count,
       CASE WHEN sb.kind = 'collection'
            THEN (SELECT count(*) FROM season_binding_collection_items ci WHERE ci.season_binding_id = sb.id AND ci.last_error IS NOT NULL)::int
            ELSE 0
       END                                                                                                        AS failed_item_count,
       CASE WHEN sb.kind = 'folder'
            THEN (SELECT count(*) FROM season_binding_folder_entries fe WHERE fe.season_binding_id = sb.id)::int
            ELSE 0
       END                                                                                                        AS entry_count,
       CASE WHEN sb.kind = 'collection'
            THEN EXISTS (SELECT 1
                         FROM leases l
                         WHERE l.key = sqlc.arg(backfill_lease_prefix)::text || sb.id
                           AND l.expires_at > now())
            ELSE false
       END::boolean                                                                                               AS running,
       CASE WHEN sb.kind = 'collection'
            THEN EXISTS (SELECT 1
                         FROM leases l
                         WHERE l.key = sqlc.arg(refetch_lease_prefix)::text || sb.id
                           AND l.expires_at > now())
            ELSE false
       END::boolean                                                                                               AS refetching
FROM season_bindings sb
LEFT JOIN season_binding_collections sbc ON sbc.season_binding_id = sb.id
WHERE sb.id = sqlc.arg(id);

-- name: ListSeasonBindingSummariesBySeries :many
-- 剧详情用：一部剧所有季的季绑定，列与 GetSeasonBindingSummary 相同，按创建顺序排列。
SELECT sqlc.embed(sb),
       sbc.adapter,
       sbc.ref,
       sbc.link,
       sbc.numbered_by_rule,
       sbc.finished,
       sbc.follow,
       sbc.status,
       sbc.last_error,
       sbc.last_checked_at,
       (SELECT count(*) FROM bindings b WHERE b.season_binding_id = sb.id)::int                                   AS binding_count,
       CASE WHEN sb.kind = 'collection'
            THEN (SELECT count(*) FROM season_binding_collection_items ci WHERE ci.season_binding_id = sb.id AND ci.last_error IS NOT NULL)::int
            ELSE 0
       END                                                                                                        AS failed_item_count,
       CASE WHEN sb.kind = 'folder'
            THEN (SELECT count(*) FROM season_binding_folder_entries fe WHERE fe.season_binding_id = sb.id)::int
            ELSE 0
       END                                                                                                        AS entry_count,
       CASE WHEN sb.kind = 'collection'
            THEN EXISTS (SELECT 1
                         FROM leases l
                         WHERE l.key = sqlc.arg(backfill_lease_prefix)::text || sb.id
                           AND l.expires_at > now())
            ELSE false
       END::boolean                                                                                               AS running,
       CASE WHEN sb.kind = 'collection'
            THEN EXISTS (SELECT 1
                         FROM leases l
                         WHERE l.key = sqlc.arg(refetch_lease_prefix)::text || sb.id
                           AND l.expires_at > now())
            ELSE false
       END::boolean                                                                                               AS refetching
FROM season_bindings sb
JOIN seasons se ON se.id = sb.season_id
LEFT JOIN season_binding_collections sbc ON sbc.season_binding_id = sb.id
WHERE se.series_id = sqlc.arg(series_id)
ORDER BY sb.id;

-- name: SetSeasonBindingFollow :execrows
-- 开关追更（只有合集的季绑定有追更）；手动开关时同时清掉限流短退避。不存在、或不是合集的季绑定时没有行。
UPDATE season_binding_collections
SET follow      = @follow,
    retry_after = NULL
WHERE season_binding_id = @id;

-- name: SetSeasonBindingDefaultOffset :exec
-- 更新季绑定的默认偏移（毫秒，调用方已持季绑定咨询锁）。
UPDATE season_bindings
SET default_offset_ms = @default_offset_ms::int
WHERE id = @id;

-- name: DeleteSeasonBinding :one
-- 用同一语句的快照取回级联删除前的文件夹条目文件集，合集返回空数组。
DELETE FROM season_bindings sb
WHERE sb.id = $1
RETURNING ARRAY(
    SELECT fe.file_set_id
    FROM season_binding_folder_entries fe
    WHERE fe.season_binding_id = sb.id
)::bigint[] AS file_set_ids;

-- name: ListSeasonBindingRemoteBindings :many
-- 按季绑定批量重新拉取：列出该季绑定建出的全部（或仅失效的）远端绑定 ID 与适配器（含尚未清理的空槽位绑定）。
SELECT br.binding_id AS id, br.adapter
FROM bindings b
JOIN binding_remotes br ON br.binding_id = b.id
JOIN episodes e ON e.id = b.episode_id
WHERE b.season_binding_id = @season_binding_id::bigint
  AND b.kind = 'remote'
  AND (NOT @dead_only::boolean OR br.status = 'dead')
ORDER BY e.number, br.binding_id;
