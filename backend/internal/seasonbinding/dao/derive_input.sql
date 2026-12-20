-- name: ListSeasonEpisodeBindings :many
-- 派生的输入：一季的全部集，连同各集上的全部绑定（没有绑定时绑定列为 null）。
-- 单条查询在同一次 MVCC 快照内同时提供槽位与占用源，避免两段查询之间的快照不一致。
SELECT e.id,
       e.number,
       e.bangumi_episode_id,
       b.id              AS binding_id,
       b.season_binding_id,
       br.adapter        AS binding_adapter,
       br.ref            AS binding_ref,
       bfs.file_set_id   AS binding_file_set_id,
       b.title           AS binding_title,
       br.status         AS binding_status
FROM episodes e
LEFT JOIN bindings b ON b.episode_id = e.id
LEFT JOIN binding_remotes br ON br.binding_id = b.id
LEFT JOIN binding_file_sources bfs ON bfs.binding_id = b.id
WHERE e.season_id = @season_id
ORDER BY e.number, b.id;

-- name: ListSeasonBindingItems :many
-- 合集上次列出的结果，按在合集里的顺序。
SELECT *
FROM season_binding_collection_items
WHERE season_binding_id = $1
ORDER BY "position";

-- name: ListSeasonBindingItemsBySeasonBindings :many
-- 批量读取多个合集季绑定上次列出的结果，按季绑定与合集内顺序排列。
SELECT *
FROM season_binding_collection_items
WHERE season_binding_id = ANY(@season_binding_ids::bigint[])
ORDER BY season_binding_id, "position";

-- name: ListSeasonEpisodeBindingsBySeasons :many
-- 批量读取多个季的全部集及其全部绑定，供 ListBySeries 在内存中按季绑定装配派生输入。
SELECT e.season_id,
       e.id,
       e.number,
       e.bangumi_episode_id,
       b.id              AS binding_id,
       b.season_binding_id,
       br.adapter        AS binding_adapter,
       br.ref            AS binding_ref,
       bfs.file_set_id   AS binding_file_set_id,
       b.title           AS binding_title,
       br.status         AS binding_status
FROM episodes e
LEFT JOIN bindings b ON b.episode_id = e.id
LEFT JOIN binding_remotes br ON br.binding_id = b.id
LEFT JOIN binding_file_sources bfs ON bfs.binding_id = b.id
WHERE e.season_id = ANY(@season_ids::bigint[])
ORDER BY e.season_id, e.number, b.id;
