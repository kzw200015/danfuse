-- name: LockEpisode :one
-- 锁住这一集到提交，期间删不掉它：创建绑定的写入事务的第一句；季绑定写入槽位时在锁住季、季绑定之后也用它锁集。
-- FOR KEY SHARE 与同步的 upsert 兼容。这一集已被删除时没有行。
SELECT id
FROM episodes
WHERE id = $1
FOR KEY SHARE;

-- name: GetSeasonBindingTitle :one
-- 建出的绑定不能单独删除、追加文件，提示里写明建出它的季绑定。
SELECT title
FROM season_bindings
WHERE id = $1;

-- name: GetBinding :one
-- 取出绑定连同其远端或文件集信息（LEFT JOIN 子表，一次读出，不查 season_binding_folder_entries）。
SELECT sqlc.embed(b),
       br.adapter,
       br.ref,
       br.duration,
       br.status,
       br.last_error,
       br.last_fetched_at,
       br.fetch_attempted_at,
       bfs.file_set_id,
       (SELECT count(*) FROM file_set_files fsf WHERE fsf.file_set_id = bfs.file_set_id)::int AS file_count
FROM bindings b
LEFT JOIN binding_remotes br ON br.binding_id = b.id
LEFT JOIN binding_file_sources bfs ON bfs.binding_id = b.id
WHERE b.id = $1;

-- name: LockBinding :one
-- 重新拉取、标为失效、追加文件、重新解析的写入事务的第一句：锁住这个绑定到提交。
-- 同一个绑定的写入因此排队执行，计数的算术准确；绑定已被删除时没有行。
SELECT id
FROM bindings
WHERE id = $1
FOR UPDATE;

-- name: LockBindingWithSource :one
-- 修改标题或删除绑定的写入事务第一句：锁住绑定并一步取出校验与 file_set 回收所需的列。绑定不存在时没有行。
SELECT b.id,
       b.kind,
       b.season_binding_id,
       bfs.file_set_id
FROM bindings b
LEFT JOIN binding_file_sources bfs ON bfs.binding_id = b.id
WHERE b.id = $1
FOR UPDATE OF b;

-- name: UpdateBinding :one
-- 部分更新绑定的偏移和/或标题，未传列保持不变；content_version 不变。
UPDATE bindings
SET offset_ms = COALESCE(sqlc.narg(offset_ms)::int, offset_ms),
    title     = COALESCE(sqlc.narg(title)::text, title)
WHERE id = @id
RETURNING id;

-- name: DeleteBindingByID :exec
-- 按 ID 删除绑定（由调用方先加锁并校验是否可删，或用于两步插入冲突时清理主表行）。
DELETE FROM bindings
WHERE id = $1;

-- name: ListBindingsBySeries :many
-- 剧详情用：一部剧所有集的绑定，按创建顺序排列；连同远端信息或文件集份数。
SELECT sqlc.embed(b),
       br.adapter,
       br.ref,
       br.duration,
       br.status,
       br.last_error,
       br.last_fetched_at,
       br.fetch_attempted_at,
       bfs.file_set_id,
       (SELECT count(*) FROM file_set_files fsf WHERE fsf.file_set_id = bfs.file_set_id)::int AS file_count
FROM bindings b
JOIN episodes e ON e.id = b.episode_id
JOIN seasons se ON se.id = e.season_id
LEFT JOIN binding_remotes br ON br.binding_id = b.id
LEFT JOIN binding_file_sources bfs ON bfs.binding_id = b.id
WHERE se.series_id = $1
ORDER BY b.id;
