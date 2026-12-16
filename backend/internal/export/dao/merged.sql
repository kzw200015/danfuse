-- name: ListBlockedWords :many
-- 合并导出用：读取当前全部屏蔽词（export 领域不依赖其他业务领域 service）。
SELECT kind, pattern
FROM blocked_words
ORDER BY id;

-- name: GetChConvertPolicy :one
-- 合并导出用：读取当前服务端简繁转换策略。
SELECT mode
FROM ch_convert_settings
WHERE id = 1;

-- name: ListDanmakuByBindings :many
-- 合并导出用：批量读取多个绑定的全部弹幕；danmaku.Merge 会按校正后时间确定性重排，无需数据库排序。
SELECT binding_id, platform, source_id, time_ms, mode, color, text
FROM danmaku
WHERE binding_id = ANY(@binding_ids::bigint[]);
