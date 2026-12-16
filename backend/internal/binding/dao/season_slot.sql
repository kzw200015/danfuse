-- name: LockEpisodes :many
-- 季绑定删除槽位时，在锁住季、季绑定之后按 ID 顺序锁住这些集到提交（随后可能在同一集上写入新的槽位），已被删除的集没有行。
SELECT id
FROM episodes
WHERE id = ANY(@ids::bigint[])
ORDER BY id
FOR KEY SHARE;

-- name: DeleteSlots :exec
-- 删掉季绑定在这些集上的槽位（它建出的绑定），弹幕与绑定子表行随外键级联删除。
DELETE FROM bindings
WHERE season_binding_id = @season_binding_id::bigint
  AND episode_id = ANY(@episode_ids::bigint[]);

-- name: LockSeasonBindingSlotBindings :many
-- 批量修改季绑定下所有槽位偏移前，锁住相关绑定并取出当前偏移供范围校验。
SELECT id, "offset"
FROM bindings
WHERE season_binding_id = $1
ORDER BY id
FOR UPDATE;

-- name: SetSeasonBindingSlotOffsets :exec
-- 将季绑定下所有槽位绑定的偏移统一设为指定值。
UPDATE bindings
SET "offset" = @binding_offset::double precision
WHERE season_binding_id = @season_binding_id::bigint;

-- name: UpdateSlotOffsetsBatch :exec
-- 按 ID 批量更新绑定偏移（用于 delta 模式下四舍五入与校验后的精准写回）。
UPDATE bindings b
SET "offset" = u."offset"
FROM (SELECT unnest(@ids::bigint[]) AS id, unnest(@offsets::double precision[]) AS "offset") u
WHERE b.id = u.id;
