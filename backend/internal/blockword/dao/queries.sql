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

-- name: CreateBlockedWordIgnoreConflict :one
-- 批量导入屏蔽词时忽略已存在的同类型、同 dedup_key 记录，未冲突时返回新建行。
INSERT INTO blocked_words (kind, pattern, dedup_key)
VALUES ($1, $2, $3)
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
