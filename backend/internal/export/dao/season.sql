-- name: GetSeason :one
-- 导出一季：zip 文件名与根目录用的剧名、季号。季不存在时没有行。
SELECT sr.title AS series_title, s.number AS season_number
FROM seasons s
JOIN series sr ON sr.id = s.series_id
WHERE s.id = $1;

-- name: ListEpisodesBySeason :many
-- 一季的全部集，按集号：zip 里的子目录按这个顺序写入。
SELECT id, number
FROM episodes
WHERE season_id = $1
ORDER BY number;

-- name: ListBindingsBySeason :many
-- 一季全部有弹幕的绑定，按集与创建顺序：供合并导出一季按集分组复用，消除每集一次绑定查询。
SELECT b.episode_id, b.id, b.offset_ms
FROM bindings b
JOIN episodes e ON e.id = b.episode_id
WHERE e.season_id = $1 AND b.danmaku_count > 0
ORDER BY b.episode_id, b.id;
