-- name: ListBindingsByEpisode :many
-- 读取一集的弹幕用：这一集的全部绑定（含失效的），按创建顺序排列。集不存在时没有行。
SELECT id, offset_ms, danmaku_count
FROM bindings
WHERE episode_id = $1
ORDER BY id;

-- name: ListDanmakuByBindings :many
-- 这些绑定落库的弹幕，时间未校正，带上所属绑定与平台。合并时重新排序，这里不排。
-- 一条 SELECT 读完：清空后重新拉取在一个事务里完成，每个绑定读到的要么全旧、要么全新。
SELECT binding_id, platform, source_id, time_ms, mode, color, text
FROM danmaku
WHERE binding_id = ANY(@binding_ids::bigint[]);

-- name: ListBindingDanmakuPage :many
-- 管理界面查看一个绑定的弹幕：时间未校正，按 (time_ms, platform, source_id) 升序，从游标之后取一页。
-- from_ms 不为 NULL 时只取这个时间及以后的（跳转）；keyword 不为 NULL 时做不区分大小写的子串匹配；游标参数为 NULL 时从头取。
-- 将 from_ms 与 after_time_ms 合成单一 time_ms 下界，使 generic plan 也能稳定下推到 danmaku_binding_id_time_ms_idx 配合 Incremental Sort。
SELECT platform, source_id, time_ms, mode, color, text
FROM danmaku
WHERE binding_id = @binding_id
  AND time_ms >= GREATEST(
      COALESCE(sqlc.narg(from_ms)::int, -2147483648),
      COALESCE(sqlc.narg(after_time_ms)::int, -2147483648)
  )
  AND (sqlc.narg(after_time_ms)::int IS NULL
       OR (time_ms, platform, source_id) > (sqlc.narg(after_time_ms)::int, sqlc.narg(after_platform)::text, sqlc.narg(after_source_id)::text))
  AND (sqlc.narg(keyword)::text IS NULL OR strpos(lower(text), sqlc.narg(keyword)::text) > 0)
ORDER BY time_ms, platform, source_id
LIMIT @page_limit;
