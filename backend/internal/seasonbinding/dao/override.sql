-- name: ListSeasonBindingOverrides :many
-- 读取单个季绑定的全部条目覆盖，按 entry_key 排序。
SELECT *
FROM season_binding_overrides
WHERE season_binding_id = $1
ORDER BY entry_key;

-- name: ListSeasonBindingOverridesBySeasonBindings :many
-- 批量读取多个季绑定的条目覆盖，按季绑定与 entry_key 排序（剧详情与待补建统计用）。
SELECT *
FROM season_binding_overrides
WHERE season_binding_id = ANY(@season_binding_ids::bigint[])
ORDER BY season_binding_id, entry_key;

-- name: DeleteSeasonBindingOverrides :exec
-- 清空季绑定的条目覆盖（保存表单时先删后插，避免交换手动指定集号时触发部分唯一索引冲突）。
DELETE FROM season_binding_overrides
WHERE season_binding_id = $1;

-- name: InsertSeasonBindingOverrides :exec
-- 批量写入季绑定的条目覆盖，各数组按下标一一对应。episode_number 为 -1 时存为 NULL（ignore）。
INSERT INTO season_binding_overrides (season_binding_id, entry_key, action, episode_number)
SELECT @season_binding_id::bigint,
       unnest(@entry_keys::text[]),
       unnest(@actions::text[]),
       nullif(unnest(@episode_numbers::int[]), -1);
