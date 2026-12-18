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
-- 批量修改季绑定下所有槽位偏移前，锁住相关绑定并取出当前偏移（毫秒）供范围校验。
SELECT id, offset_ms
FROM bindings
WHERE season_binding_id = @season_binding_id::bigint
ORDER BY id
FOR UPDATE;

-- name: SetSeasonBindingSlotOffsets :exec
-- 将季绑定下所有槽位绑定的偏移统一设为指定值（毫秒）。
UPDATE bindings
SET offset_ms = @offset_ms::int
WHERE season_binding_id = @season_binding_id::bigint;

-- name: AddSeasonBindingSlotOffsets :exec
-- 将季绑定下所有槽位绑定的偏移统一叠加指定增量（毫秒，调用方已锁行并校验不越界）。
UPDATE bindings
SET offset_ms = offset_ms + @delta_ms::int
WHERE season_binding_id = @season_binding_id::bigint;
