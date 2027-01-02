-- name: ListSeries :many
-- 剧列表：全部剧连同季数、集数和绑定统计，一条 SQL 聚合。没有季、集、绑定的计为 0。
-- 绑定先按集、集再按季汇总，避免多绑定展开后对整份目录做多次 DISTINCT。following 表示有开着追更的合集季绑定。
-- dead_source_count 统计失效的远端绑定（binding_remotes.status = 'dead'）与失效的合集季绑定（season_binding_collections.status = 'dead'）。
-- season_binding_failure_count 统计条目补建失败数与追更开启且未失效的合集检查失败数；不含单集临时拉取失败、已关追更的历史检查失败和任何失效状态。
-- tmdb_id 用来在列表上标出没有 TMDB ID、按标题和年份对应的剧。
WITH sbc_stats AS (
    SELECT ese.series_id,
           count(*) FILTER (WHERE sbc.status = 'dead')::int                                                AS dead_collections,
           count(*) FILTER (WHERE sbc.status = 'active' AND sbc.follow AND sbc.last_error IS NOT NULL)::int AS check_failures,
           bool_or(sbc.follow)                                                                             AS following
    FROM season_binding_collections sbc
    JOIN season_bindings sb ON sb.id = sbc.season_binding_id
    JOIN seasons ese ON ese.id = sb.season_id
    GROUP BY ese.series_id
),
sbci_stats AS (
    SELECT ese.series_id,
           count(*)::int AS item_failures
    FROM season_binding_collection_items sbci
    JOIN season_bindings sb ON sb.id = sbci.season_binding_id
    JOIN seasons ese ON ese.id = sb.season_id
    WHERE sbci.last_error IS NOT NULL
    GROUP BY ese.series_id
),
binding_stats AS (
    SELECT b.episode_id,
           count(*)::int               AS binding_count,
           count(br.binding_id)::int   AS dead_count
    FROM bindings b
    LEFT JOIN binding_remotes br ON br.binding_id = b.id AND br.status = 'dead'
    GROUP BY b.episode_id
),
episode_stats AS (
    SELECT e.season_id,
           count(*)::int               AS episode_count,
           count(bs.episode_id)::int   AS bound_episode_count,
           sum(bs.binding_count)::int  AS binding_count,
           sum(bs.dead_count)::int     AS dead_count
    FROM episodes e
    LEFT JOIN binding_stats bs ON bs.episode_id = e.id
    GROUP BY e.season_id
)
SELECT s.id, s.type, s.title, s.original_title, s.year, s.premiere_date, s.tmdb_id, s.poster_sha256,
       count(se.id)::int                                                          AS season_count,
       COALESCE(sum(es.episode_count), 0)::int                                    AS episode_count,
       COALESCE(sum(es.bound_episode_count), 0)::int                              AS bound_episode_count,
       COALESCE(sum(es.binding_count), 0)::int                                    AS binding_count,
       (COALESCE(sum(es.dead_count), 0) + COALESCE(sbc.dead_collections, 0))::int AS dead_source_count,
       (COALESCE(sbc.check_failures, 0) + COALESCE(sbci.item_failures, 0))::int   AS season_binding_failure_count,
       COALESCE(sbc.following, false)::bool                                       AS following
FROM series s
LEFT JOIN seasons se ON se.series_id = s.id
LEFT JOIN episode_stats es ON es.season_id = se.id
LEFT JOIN sbc_stats sbc ON sbc.series_id = s.id
LEFT JOIN sbci_stats sbci ON sbci.series_id = s.id
GROUP BY s.id, sbc.dead_collections, sbc.check_failures, sbc.following, sbci.item_failures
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
SELECT id, number, title, bangumi_subject_id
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

-- name: DeleteSeries :one
-- RETURNING 子查询通过同一语句的快照读取级联删除前的归属。独立绑定和文件夹条目各自持有文件集，
-- 槽位绑定复用条目的文件集，未建出槽位的条目也要回收。
DELETE FROM series s
WHERE s.id = $1
RETURNING ARRAY(
    SELECT bfs.file_set_id
    FROM seasons se
    JOIN episodes e ON e.season_id = se.id
    JOIN bindings b ON b.episode_id = e.id
    JOIN binding_file_sources bfs ON bfs.binding_id = b.id
    WHERE se.series_id = s.id AND b.season_binding_id IS NULL
    UNION ALL
    SELECT fe.file_set_id
    FROM seasons se
    JOIN season_bindings sb ON sb.season_id = se.id
    JOIN season_binding_folder_entries fe ON fe.season_binding_id = sb.id
    WHERE se.series_id = s.id
)::bigint[] AS file_set_ids;

-- name: DeleteSeason :one
-- 删除一季，返回本季独立绑定和文件夹条目的文件集。
DELETE FROM seasons se
WHERE se.id = $1
RETURNING ARRAY(
    SELECT bfs.file_set_id
    FROM episodes e
    JOIN bindings b ON b.episode_id = e.id
    JOIN binding_file_sources bfs ON bfs.binding_id = b.id
    WHERE e.season_id = se.id AND b.season_binding_id IS NULL
    UNION ALL
    SELECT fe.file_set_id
    FROM season_bindings sb
    JOIN season_binding_folder_entries fe ON fe.season_binding_id = sb.id
    WHERE sb.season_id = se.id
)::bigint[] AS file_set_ids;

-- name: DeleteEpisode :one
-- 仅独立文件绑定随集释放文件集，文件夹条目留给重新同步后的补建。
DELETE FROM episodes e
WHERE e.id = $1
RETURNING ARRAY(
    SELECT bfs.file_set_id
    FROM bindings b
    JOIN binding_file_sources bfs ON bfs.binding_id = b.id
    WHERE b.episode_id = e.id AND b.season_binding_id IS NULL
)::bigint[] AS file_set_ids;
