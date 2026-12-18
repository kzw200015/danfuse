-- name: ListSeries :many
-- 剧列表：全部剧连同季数、集数和绑定统计，一条 SQL 聚合。没有季、集、绑定的计为 0。
-- 一集有多个绑定时连接出多行，所以季数、集数、已绑定集数都按 DISTINCT 计。following 表示有开着追更的合集季绑定。
-- dead_binding_count 只统计远端绑定（binding_remotes.status = 'dead'）。
-- tmdb_id 用来在列表上标出没有 TMDB ID、按标题和年份对应的剧。
WITH sbc_stats AS (
    SELECT ese.series_id,
           count(*) FILTER (WHERE sbc.status = 'dead' OR sbc.last_error IS NOT NULL)::int AS col_errors,
           bool_or(sbc.follow)                                                            AS following
    FROM season_binding_collections sbc
    JOIN season_bindings sb ON sb.id = sbc.season_binding_id
    JOIN seasons ese ON ese.id = sb.season_id
    GROUP BY ese.series_id
),
sbci_stats AS (
    SELECT ese.series_id,
           count(*)::int AS item_errors
    FROM season_binding_collection_items sbci
    JOIN season_bindings sb ON sb.id = sbci.season_binding_id
    JOIN seasons ese ON ese.id = sb.season_id
    WHERE sbci.last_error IS NOT NULL
    GROUP BY ese.series_id
)
SELECT s.id, s.type, s.title, s.original_title, s.year, s.premiere_date, s.tmdb_id, s.poster_sha256,
       count(DISTINCT se.id)::int                                         AS season_count,
       count(DISTINCT e.id)::int                                          AS episode_count,
       count(DISTINCT b.episode_id)::int                                  AS bound_episode_count,
       count(b.id)::int                                                   AS binding_count,
       count(br.binding_id) FILTER (WHERE br.status = 'dead')::int        AS dead_binding_count,
       (COALESCE(sbc.col_errors, 0) + COALESCE(sbci.item_errors, 0))::int AS season_binding_error_count,
       COALESCE(sbc.following, false)::bool                               AS following
FROM series s
LEFT JOIN seasons se ON se.series_id = s.id
LEFT JOIN episodes e ON e.season_id = se.id
LEFT JOIN bindings b ON b.episode_id = e.id
LEFT JOIN binding_remotes br ON br.binding_id = b.id
LEFT JOIN sbc_stats sbc ON sbc.series_id = s.id
LEFT JOIN sbci_stats sbci ON sbci.series_id = s.id
GROUP BY s.id, sbc.col_errors, sbc.following, sbci.item_errors
ORDER BY s.id;

-- name: GetSeries :one
-- 不取 poster_data，仅带回 poster_sha256 供生成海报版本哈希。
SELECT id, type, title, original_title, year, premiere_date, tmdb_id, catalog_source_id, poster_sha256
FROM series
WHERE id = $1;

-- name: GetSeriesPoster :one
-- 海报接口用：原始字节、content-type 与 sha256（无海报时无行）。
SELECT poster_content_type AS content_type,
       poster_data         AS data,
       poster_sha256       AS sha256
FROM series
WHERE id = $1
  AND poster_data IS NOT NULL;

-- name: ListSeasonsBySeries :many
-- 剧详情、同步重算搜索列用：只选这几列，不取搜索列本身。
SELECT id, number, title
FROM seasons
WHERE series_id = $1
ORDER BY number;

-- name: ListEpisodesBySeries :many
-- 一部剧的全部集，按集号排序。
SELECT e.*
FROM episodes e
JOIN seasons se ON se.id = e.season_id
WHERE se.series_id = $1
ORDER BY e.number;

-- name: LockSeriesForUpdate :one
SELECT id
FROM series
WHERE id = $1
FOR UPDATE;

-- name: LockSeasonsBySeriesForUpdate :many
SELECT id
FROM seasons
WHERE series_id = $1
ORDER BY id
FOR UPDATE;

-- name: LockEpisodesBySeriesForUpdate :many
SELECT e.id
FROM episodes e
JOIN seasons se ON se.id = e.season_id
WHERE se.series_id = $1
ORDER BY e.id
FOR UPDATE OF e;

-- name: ListFileSetIDsBySeries :many
-- 删剧前收集本剧全部独立文件绑定与文件夹条目的 file_set_id，删剧后由 binding.Service.DeleteFileSetsInTx 回收。
SELECT bfs.file_set_id
FROM binding_file_sources bfs
JOIN bindings b ON b.id = bfs.binding_id
JOIN episodes e ON e.id = b.episode_id
JOIN seasons se ON se.id = e.season_id
WHERE se.series_id = $1
  AND b.season_binding_id IS NULL
UNION
SELECT fe.file_set_id
FROM season_binding_folder_entries fe
JOIN season_bindings sb ON sb.id = fe.season_binding_id
JOIN seasons se ON se.id = sb.season_id
WHERE se.series_id = $1
ORDER BY file_set_id;

-- name: DeleteSeries :exec
-- 删除一部剧，季、集、季绑定、绑定、弹幕和内联海报一起删除。
DELETE FROM series
WHERE id = $1;

-- name: LockSeasonForUpdate :one
SELECT id
FROM seasons
WHERE id = $1
FOR UPDATE;

-- name: LockEpisodesBySeasonForUpdate :many
SELECT id
FROM episodes
WHERE season_id = $1
ORDER BY id
FOR UPDATE;

-- name: ListFileSetIDsBySeason :many
-- 删季前收集本季全部独立文件绑定与文件夹条目的 file_set_id，删季后由 binding.Service.DeleteFileSetsInTx 回收。
SELECT bfs.file_set_id
FROM binding_file_sources bfs
JOIN bindings b ON b.id = bfs.binding_id
JOIN episodes e ON e.id = b.episode_id
WHERE e.season_id = $1
  AND b.season_binding_id IS NULL
UNION
SELECT fe.file_set_id
FROM season_binding_folder_entries fe
JOIN season_bindings sb ON sb.id = fe.season_binding_id
WHERE sb.season_id = $1
ORDER BY file_set_id;

-- name: DeleteSeason :exec
-- 删除一季，集、季绑定、绑定和弹幕随外键级联删除。
DELETE FROM seasons
WHERE id = $1;

-- name: LockEpisodeForUpdate :one
SELECT id
FROM episodes
WHERE id = $1
FOR UPDATE;

-- name: ListStandaloneFileSetIDsByEpisode :many
-- 删集前只收集这一集的独立文件绑定（season_binding_id IS NULL）的 file_set_id；
-- 绝不收集季绑定槽位引用的文件夹条目 file_set。
SELECT bfs.file_set_id
FROM binding_file_sources bfs
JOIN bindings b ON b.id = bfs.binding_id
WHERE b.episode_id = $1
  AND b.season_binding_id IS NULL
ORDER BY bfs.file_set_id;

-- name: DeleteEpisode :exec
-- 删除一集，绑定和弹幕随外键级联删除。
DELETE FROM episodes
WHERE id = $1;
