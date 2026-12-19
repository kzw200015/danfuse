-- name: DeleteSlots :exec
-- 删掉季绑定在这些集上的槽位（它建出的绑定），弹幕与绑定子表行随外键级联删除。
DELETE FROM bindings
WHERE season_binding_id = @season_binding_id::bigint
  AND episode_id = ANY(@episode_ids::bigint[]);

-- name: SetSeasonBindingSlotOffsets :exec
-- 将季绑定下所有槽位绑定的偏移统一设为指定值（毫秒）。
UPDATE bindings
SET offset_ms = @offset_ms::int
WHERE season_binding_id = @season_binding_id::bigint;

-- name: AddSeasonBindingSlotOffsets :exec
-- 将季绑定下所有槽位绑定的偏移统一叠加指定增量（毫秒），越界由 bindings_offset_ms_check 原子拒绝。
UPDATE bindings
SET offset_ms = offset_ms + @delta_ms::int
WHERE season_binding_id = @season_binding_id::bigint;
