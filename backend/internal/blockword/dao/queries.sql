-- name: ListBlockedWords :many
-- 全部屏蔽词，新加的在前。
SELECT id, kind, pattern, created_at
FROM blocked_words
ORDER BY id DESC;

-- name: CreateBlockedWord :one
-- 同类型、dedup_key 相同时违反唯一约束。
INSERT INTO blocked_words (kind, pattern, dedup_key)
VALUES ($1, $2, $3)
RETURNING id, kind, pattern, created_at;

-- name: DeleteBlockedWord :execrows
DELETE FROM blocked_words
WHERE id = $1;

-- name: BatchCreateBlockedWords :many
-- 单条 SQL 批量导入屏蔽词：按数组位置顺序插入并忽略已存在的 (kind, dedup_key)，返回实际新建的行。
INSERT INTO blocked_words (kind, pattern, dedup_key)
SELECT u.kind, u.pattern, u.dedup_key
FROM (
    SELECT unnest(@kinds::text[]) AS kind,
           unnest(@patterns::text[]) AS pattern,
           unnest(@dedup_keys::text[]) AS dedup_key
) u
ON CONFLICT (kind, dedup_key) DO NOTHING
RETURNING id, kind, pattern, created_at;

-- name: EpisodeExistsForTest :one
SELECT EXISTS (SELECT 1 FROM episodes WHERE id = $1);

-- name: ListEpisodeDanmakuForTest :many
-- 按集试测屏蔽词：读取该集全部绑定保存的弹幕时间与正文（不修改数据库）。
SELECT d.time_ms, d.text
FROM danmaku d
JOIN bindings b ON b.id = d.binding_id
WHERE b.episode_id = $1
ORDER BY d.time_ms, d.platform, d.source_id;
