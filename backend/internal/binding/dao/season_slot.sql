-- name: DeleteSlots :exec
-- 删掉季绑定在这些集上的槽位（它建出的绑定），弹幕与绑定子表行随外键级联删除。
DELETE FROM bindings
WHERE season_binding_id = @season_binding_id::bigint
  AND episode_id = ANY(@episode_ids::bigint[]);

-- name: ListSeasonBindingSlotOffsets :many
-- 批量叠加季绑定下所有槽位偏移前，在已持季绑定咨询锁的事务内读取当前偏移（毫秒）供范围校验。
SELECT id, offset_ms
FROM bindings
WHERE season_binding_id = @season_binding_id::bigint
ORDER BY id;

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
