-- name: SeasonExists :one
-- 预览、创建季绑定前确认这一季存在，请求平台、解析文件之前就能返回 404。
SELECT EXISTS (SELECT 1 FROM seasons WHERE id = $1);

-- name: LockSeason :one
-- 写入事务的第一句：锁住这一季到提交，期间删不掉它。这一季已被删除时没有行。
SELECT id
FROM seasons
WHERE id = $1
FOR KEY SHARE;

-- name: LockSeasonBindingForUpdate :one
-- 保存表单、删除季绑定、文件夹的写入事务里锁季之后锁住季绑定（FOR UPDATE）：与进行中的补建写入、另一次写入排队。季绑定已被删除时没有行。
SELECT *
FROM season_bindings
WHERE id = $1
FOR UPDATE;

-- name: GetSeasonBinding :one
-- 季绑定连同合集子表信息（LEFT JOIN）。不存在时没有行。
SELECT sqlc.embed(sb),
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
LEFT JOIN season_binding_collections sbc ON sbc.season_binding_id = sb.id
WHERE sb.id = $1;

-- name: GetSeasonBindingSummary :one
-- 季绑定的 JSON：连同合集子表信息、它建出的绑定数、文件夹条目数（合集为 0），以及是否正在补建
-- （有没有没过期的、按季绑定的租约，见 database.LeaseSeasonBackfill，lease_prefix 为它的前缀）。不存在时没有行。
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
       (SELECT count(*) FROM season_binding_collection_items ci WHERE ci.season_binding_id = sb.id AND ci.last_error IS NOT NULL)::int AS failed_item_count,
       (SELECT count(*) FROM season_binding_folder_entries fe WHERE fe.season_binding_id = sb.id)::int            AS entry_count,
       EXISTS (SELECT 1
               FROM leases l
               WHERE l.key = sqlc.arg(lease_prefix)::text || sb.id
                 AND l.expires_at > now())::boolean                                                AS running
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
       (SELECT count(*) FROM season_binding_collection_items ci WHERE ci.season_binding_id = sb.id AND ci.last_error IS NOT NULL)::int AS failed_item_count,
       (SELECT count(*) FROM season_binding_folder_entries fe WHERE fe.season_binding_id = sb.id)::int            AS entry_count,
       EXISTS (SELECT 1
               FROM leases l
               WHERE l.key = sqlc.arg(lease_prefix)::text || sb.id
                 AND l.expires_at > now())::boolean                                                AS running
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
-- 更新季绑定的默认偏移（调用方已锁住季与季绑定）。
UPDATE season_bindings
SET default_offset = @default_offset::double precision
WHERE id = @id;

-- name: ListFolderEntryFileSetIDs :many
-- 删除文件夹季绑定前在锁后收集全部条目的 file_set_id，删掉季绑定后交给 binding.Service.DeleteFileSetsInTx 回收。
SELECT file_set_id
FROM season_binding_folder_entries
WHERE season_binding_id = $1
ORDER BY id;

-- name: DeleteSeasonBinding :exec
-- 删除季绑定：它建出的绑定、合集子表、合集条目表、文件夹条目随外键级联删除；file_sets 由调用方在同事务内显式回收。
DELETE FROM season_bindings
WHERE id = $1;
