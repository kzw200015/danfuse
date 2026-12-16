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
