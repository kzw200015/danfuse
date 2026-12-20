-- name: SeasonBindingExists :one
-- 补建写入一个槽位时在已持咨询锁的事务内确认季绑定仍然存在。
SELECT EXISTS (SELECT 1 FROM season_bindings WHERE id = $1);

-- name: SetSeasonBindingItemError :exec
-- 条目补建失败：记下原因和时间，下次补建再试。error 为 null 时清掉（补建成功、按已有同源绑定跳过），
-- 原本就没有错误时跳过无效改写。
UPDATE season_binding_collection_items
SET last_error    = sqlc.narg(error),
    last_error_at = sqlc.narg(error_at)
WHERE season_binding_id = sqlc.arg(season_binding_id)
  AND ref = sqlc.arg(ref)
  AND (sqlc.narg(error)::text IS NOT NULL
       OR sqlc.narg(error_at)::timestamptz IS NOT NULL
       OR last_error IS NOT NULL
       OR last_error_at IS NOT NULL);

-- name: ClearSeasonBindingItemErrors :exec
-- 批量清掉不再需要新建或替换拉取的条目（已忽略、起始集之前、对不上、目录无对应集、已保留或已有同源绑定）残留的失败记录，
-- 仅保留待补建条目（keep_refs）的失败记录以减少稳态传参与 jsonb 解析开销。
UPDATE season_binding_collection_items i
SET last_error    = NULL,
    last_error_at = NULL
WHERE i.season_binding_id = @season_binding_id::bigint
  AND i.last_error IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM unnest(@keep_refs::text[]) AS r (ref) WHERE r.ref::jsonb = i.ref);

-- name: FinishSeasonBindingCheck :exec
-- 一次检查结束（正常结束，或因错误、限流结束）：上次检查时间写为这一轮的开始时间，记下结束时的错误（没有时为 null）
-- 与可选的限流短退避截止时间；dead 时标为失效；auto_unfollow 为 true 时自动关闭追更（已完结且全集无错无缺补齐）。
UPDATE season_binding_collections
SET last_checked_at = sqlc.arg(checked_at)::timestamptz,
    last_error      = sqlc.narg(error),
    retry_after     = sqlc.narg(retry_after)::timestamptz,
    status          = CASE WHEN sqlc.arg(dead)::boolean THEN 'dead' ELSE status END,
    follow          = CASE WHEN sqlc.arg(auto_unfollow)::boolean THEN false ELSE follow END
WHERE season_binding_id = sqlc.arg(id);

-- name: ListDueSeasonBindings :many
-- 追更的扫描：追更开着、并且满足以下任一条件的合集季绑定，按上次检查时间从早到晚，每个条件各是一列（到期的原因，记进日志）：
--   never_checked 从没检查过；interval_due 距上次检查已满一个检查周期（due_before = 现在 - 检查周期）；
--   new_episodes 这一季里有集的建出时间晚于上次检查时间；retry_due 上次限流短退避已到期。
-- 检查周期由调用方按配置传入，时间规则只写在 service 里。仅扫描合集子表（跳过文件夹季绑定）。
-- id 不为空时只看这一个季绑定：扫描拿到它的租约之后再确认一次仍然到期。
SELECT id, never_checked, interval_due, new_episodes, retry_due
FROM (SELECT sb.id,
             sbc.last_checked_at,
             (sbc.last_checked_at IS NULL)::boolean AS never_checked,
             COALESCE(sbc.last_checked_at <= sqlc.arg(due_before)::timestamptz, false)::boolean AS interval_due,
             EXISTS (SELECT 1 FROM episodes e WHERE e.season_id = sb.season_id AND e.created_at > sbc.last_checked_at) AS new_episodes,
             (sbc.retry_after IS NOT NULL AND sbc.retry_after <= sqlc.arg(now)::timestamptz)::boolean AS retry_due
      FROM season_bindings sb
      JOIN season_binding_collections sbc ON sbc.season_binding_id = sb.id
      WHERE sbc.follow
        AND (sqlc.narg(id)::bigint IS NULL OR sb.id = sqlc.narg(id)::bigint)) d
WHERE never_checked OR interval_due OR new_episodes OR retry_due
ORDER BY last_checked_at NULLS FIRST, id;
