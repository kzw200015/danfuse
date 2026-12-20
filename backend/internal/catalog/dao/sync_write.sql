-- name: UpdateSeriesByTMDBID :one
-- 按身份 (type, tmdb_id) 更新一部剧：标题、年份、原名、首播日期、目录源 ID 与规范化搜索文本都随目录源覆盖（见 docs/adr/0007）。没有这部剧时没有行。
-- 仅带回海报比对所需的列（poster_sha256 / poster_tag），不拉取 poster_data。
UPDATE series
SET title                 = sqlc.arg(title),
    original_title        = sqlc.arg(original_title),
    search_title          = sqlc.arg(search_title),
    search_original_title = sqlc.arg(search_original_title),
    year                  = sqlc.arg(year),
    premiere_date         = sqlc.arg(premiere_date),
    catalog_source_id     = sqlc.arg(catalog_source_id),
    updated_at            = sqlc.arg(updated_at)
WHERE type = sqlc.arg(type)
  AND tmdb_id = sqlc.arg(tmdb_id)::bigint
RETURNING id, poster_sha256, poster_tag;

-- name: AdoptSeriesByNaturalKey :one
-- 按自然键 (type, title, year) 在没有 TMDB ID 的剧里找一部，覆盖原名、首播日期、目录源 ID、规范化搜索文本并补上 TMDB ID（目录源没给时仍为空）。
-- 年份都为空也算同一部剧。没有这部剧时没有行。
UPDATE series
SET original_title        = sqlc.arg(original_title),
    search_title          = sqlc.arg(search_title),
    search_original_title = sqlc.arg(search_original_title),
    premiere_date         = sqlc.arg(premiere_date),
    tmdb_id               = sqlc.arg(tmdb_id),
    catalog_source_id     = sqlc.arg(catalog_source_id),
    updated_at            = sqlc.arg(updated_at)
WHERE type = sqlc.arg(type)
  AND title = sqlc.arg(title)
  AND year IS NOT DISTINCT FROM sqlc.narg(year)::int
  AND tmdb_id IS NULL
RETURNING id, poster_sha256, poster_tag;

-- name: InsertSeries :one
INSERT INTO series (type, title, original_title, search_title, search_original_title, year, premiere_date, tmdb_id, catalog_source_id, created_at, updated_at)
VALUES (sqlc.arg(type), sqlc.arg(title), sqlc.arg(original_title), sqlc.arg(search_title), sqlc.arg(search_original_title),
        sqlc.arg(year), sqlc.arg(premiere_date), sqlc.arg(tmdb_id), sqlc.arg(catalog_source_id), sqlc.arg(now)::timestamptz, sqlc.arg(now)::timestamptz)
RETURNING id;

-- name: ListKnownPosterTags :many
-- 同步前读取已有海报及标记的剧，供目录源跳过未变海报的重复下载。
SELECT catalog_source_id, poster_tag
FROM series
WHERE catalog_source_id IS NOT NULL
  AND poster_data IS NOT NULL
  AND poster_tag <> '';

-- name: SetSeriesPoster :exec
-- 更新或清空剧的内联海报与标记，清空时 content_type/data/sha256 为 null、poster_tag 为空串。
UPDATE series
SET poster_content_type = sqlc.narg(content_type)::text,
    poster_data         = sqlc.narg(data)::bytea,
    poster_sha256       = sqlc.narg(sha256)::bytea,
    poster_tag          = sqlc.arg(poster_tag)::text
WHERE id = sqlc.arg(id);

-- name: SetSeriesPosterTag :exec
-- 海报字节未变时仅更新标记（或重置空标记）。
UPDATE series
SET poster_tag = sqlc.arg(poster_tag)::text
WHERE id = sqlc.arg(id);

-- name: UpsertSeason :one
-- 按自然键 (series_id, number) 写入一季：匹配上就用目录源的数据覆盖键以外的字段，匹配不上就新增。
-- created 表示这一行是这次新增的：新插入的行 xmax 为 0，ON CONFLICT DO UPDATE 更新过的行不为 0。
INSERT INTO seasons (series_id, number, title, search_title, bangumi_subject_id, created_at, updated_at)
VALUES (sqlc.arg(series_id), sqlc.arg(number), sqlc.arg(title), sqlc.arg(search_title), sqlc.arg(bangumi_subject_id), sqlc.arg(now)::timestamptz, sqlc.arg(now)::timestamptz)
ON CONFLICT (series_id, number) DO UPDATE
SET title              = excluded.title,
    search_title       = excluded.search_title,
    bangumi_subject_id = excluded.bangumi_subject_id,
    updated_at         = excluded.updated_at
RETURNING id, (xmax = 0)::boolean AS created;

-- name: UpsertEpisodes :one
-- 一条语句写入一季的集，按自然键 (season_id, number) 匹配：匹配上且标题、时长或 Bangumi ID 变了就覆盖，没变的不重写；匹配不上就新增。
-- created_at 与 updated_at 均由应用传入，避免与追更的 last_checked_at 混用数据库与应用两套时钟。
-- 返回新增的集数（新插入的行 xmax 为 0）。标题空串、时长 -1、Bangumi ID -1 存为 null。
-- 同一批里集号不能重复（ON CONFLICT DO UPDATE 不能在一条语句里改同一行两次），调用方先去重。
WITH written AS (
    INSERT INTO episodes (season_id, number, title, duration, bangumi_episode_id, created_at, updated_at)
    SELECT @season_id::bigint,
           unnest(@numbers::int[]),
           nullif(unnest(@titles::text[]), ''),
           nullif(unnest(@durations::int[]), -1),
           nullif(unnest(@bangumi_episode_ids::bigint[]), -1),
           @now::timestamptz,
           @now::timestamptz
    ON CONFLICT (season_id, number) DO UPDATE
    SET title              = excluded.title,
        duration           = excluded.duration,
        bangumi_episode_id = excluded.bangumi_episode_id,
        updated_at         = excluded.updated_at
    WHERE (episodes.title, episodes.duration, episodes.bangumi_episode_id)
        IS DISTINCT FROM (excluded.title, excluded.duration, excluded.bangumi_episode_id)
    RETURNING xmax = 0 AS created
)
SELECT count(*) FILTER (WHERE created)::int
FROM written;
