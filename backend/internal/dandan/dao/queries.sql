-- name: SearchSeasonsByTMDBID :many
-- 无搜索关键词时按 TMDB ID 精确查找季，按剧名长度 → 剧级绑定 → 年份降序 → 剧 ID → 季号（特别篇最后）排序。
SELECT se.id, se.number, s.type, s.title, s.original_title, s.year
FROM seasons se
JOIN series s ON s.id = se.series_id
WHERE s.tmdb_id = sqlc.arg(tmdb_id)::bigint
  AND (sqlc.narg(series_type)::text IS NULL OR s.type = sqlc.narg(series_type)::text)
  AND (sqlc.narg(season)::int IS NULL OR se.number = sqlc.narg(season)::int)
  AND (NOT sqlc.arg(exclude_special)::boolean OR se.number <> 0)
  AND (sqlc.narg(episode)::int IS NULL
    OR EXISTS (SELECT 1 FROM episodes e WHERE e.season_id = se.id AND e.number = sqlc.narg(episode)::int))
ORDER BY char_length(s.title) ASC,
         EXISTS (
             SELECT 1
             FROM seasons se2
             JOIN episodes e ON e.season_id = se2.id
             JOIN bindings b ON b.episode_id = e.id
             WHERE se2.series_id = s.id
         ) DESC,
         s.year DESC NULLS LAST,
         s.id ASC,
         (se.number = 0) ASC,
         se.number ASC
LIMIT sqlc.arg(max_rows);

-- name: SearchSeasonsMain :many
-- 弹弹 API 主路径搜索：基于规范化搜索列与表达式 pg_trgm GIN 索引完成精确、前缀、子串（含词边界与数字边界守卫）及多词全命中，
-- 覆盖剧名、原名、季标题与跨字段组合，并支持查询变体数组（双语段、去末尾季号/年份变体）。
-- 排序：年份命中 → 匹配等级 → 字段档位 → 整词边界 → 覆盖率 → 字段长度 → 剧级绑定优先 → 年份降序 → 剧 ID → 季号（特别篇最后）。
WITH variants AS (
    SELECT q_words,
           replace(q_words, ' ', '') AS q_compact,
           q_anchor,
           q_has_cjk,
           (q_words ~ '[0-9]$') AS q_end_digit,
           q_req_tv_season,
           q_req_year,
           q_prefer_year
    FROM (
        SELECT unnest(@q_words::text[]) AS q_words,
               unnest(@q_anchors::text[]) AS q_anchor,
               unnest(@q_has_cjks::boolean[]) AS q_has_cjk,
               unnest(@q_req_tv_seasons::int[]) AS q_req_tv_season,
               unnest(@q_req_years::int[]) AS q_req_year,
               unnest(@q_prefer_years::int[]) AS q_prefer_year
    ) raw_v
),
scoped AS NOT MATERIALIZED (
    SELECT se.id,
           se.series_id,
           se.number,
           s.type,
           s.title,
           s.original_title,
           s.year,
           s.search_title,
           s.search_original_title,
           se.search_title AS season_search_title
    FROM seasons se
    JOIN series s ON s.id = se.series_id
    WHERE (sqlc.narg(tmdb_id)::bigint IS NULL OR s.tmdb_id = sqlc.narg(tmdb_id)::bigint)
      AND (sqlc.narg(series_type)::text IS NULL OR s.type = sqlc.narg(series_type)::text)
      AND (sqlc.narg(season)::int IS NULL OR se.number = sqlc.narg(season)::int)
      AND (NOT sqlc.arg(exclude_special)::boolean OR se.number <> 0)
),
-- 分支 1~3 用 q_anchor（单词即 q_compact，多词取最长词元）做单条可走表达式 gin_trgm_ops 索引的预过滤
matched_fields AS (
    SELECT b.id, b.series_id, b.number, b.type, b.title, b.original_title, b.year,
           0::int AS field_rank, b.search_title AS w, replace(b.search_title, ' ', '') AS c,
           v.q_words, v.q_compact, v.q_has_cjk, v.q_end_digit, v.q_req_tv_season, v.q_prefer_year
    FROM scoped b
    JOIN variants v ON b.search_title <> ''
      AND (v.q_req_tv_season = 0 OR (b.type = 'tv' AND b.number = v.q_req_tv_season))
      AND (v.q_req_year = 0 OR b.year = v.q_req_year)
      AND replace(b.search_title, ' ', '') LIKE '%' || v.q_anchor || '%'
    UNION ALL
    SELECT b.id, b.series_id, b.number, b.type, b.title, b.original_title, b.year,
           1::int, b.search_original_title, replace(b.search_original_title, ' ', ''),
           v.q_words, v.q_compact, v.q_has_cjk, v.q_end_digit, v.q_req_tv_season, v.q_prefer_year
    FROM scoped b
    JOIN variants v ON b.search_original_title <> ''
      AND (v.q_req_tv_season = 0 OR (b.type = 'tv' AND b.number = v.q_req_tv_season))
      AND (v.q_req_year = 0 OR b.year = v.q_req_year)
      AND replace(b.search_original_title, ' ', '') LIKE '%' || v.q_anchor || '%'
    UNION ALL
    SELECT b.id, b.series_id, b.number, b.type, b.title, b.original_title, b.year,
           2::int, b.season_search_title, replace(b.season_search_title, ' ', ''),
           v.q_words, v.q_compact, v.q_has_cjk, v.q_end_digit, v.q_req_tv_season, v.q_prefer_year
    FROM scoped b
    JOIN variants v ON b.season_search_title <> ''
      AND (v.q_req_tv_season = 0 OR (b.type = 'tv' AND b.number = v.q_req_tv_season))
      AND (v.q_req_year = 0 OR b.year = v.q_req_year)
      AND replace(b.season_search_title, ' ', '') LIKE '%' || v.q_anchor || '%'
    UNION ALL
    SELECT b.id, b.series_id, b.number, b.type, b.title, b.original_title, b.year,
           3::int, trim(b.search_title || ' ' || b.season_search_title),
           replace(b.search_title, ' ', '') || replace(b.season_search_title, ' ', ''),
           v.q_words, v.q_compact, v.q_has_cjk, v.q_end_digit, v.q_req_tv_season, v.q_prefer_year
    FROM scoped b
    JOIN variants v ON b.season_search_title <> ''
      AND (v.q_req_tv_season = 0 OR (b.type = 'tv' AND b.number = v.q_req_tv_season))
      AND (v.q_req_year = 0 OR b.year = v.q_req_year)
    UNION ALL
    SELECT b.id, b.series_id, b.number, b.type, b.title, b.original_title, b.year,
           3::int, trim(b.search_original_title || ' ' || b.season_search_title),
           replace(b.search_original_title, ' ', '') || replace(b.season_search_title, ' ', ''),
           v.q_words, v.q_compact, v.q_has_cjk, v.q_end_digit, v.q_req_tv_season, v.q_prefer_year
    FROM scoped b
    JOIN variants v ON b.search_original_title <> '' AND b.season_search_title <> ''
      AND (v.q_req_tv_season = 0 OR (b.type = 'tv' AND b.number = v.q_req_tv_season))
      AND (v.q_req_year = 0 OR b.year = v.q_req_year)
),
hits AS (
    SELECT f.id,
           f.series_id,
           f.number,
           f.type,
           f.title,
           f.original_title,
           f.year,
           COALESCE(f.q_prefer_year > 0 AND f.year = f.q_prefer_year, false) AS year_matched,
           CASE
               WHEN f.c = f.q_compact THEN 5
               WHEN f.q_req_tv_season > 0 THEN 0
               WHEN (f.c LIKE f.q_compact || '%'
                     AND (NOT f.q_end_digit OR substr(f.c, char_length(f.q_compact) + 1, 1) !~ '[0-9]'))
                 OR (NOT f.q_has_cjk AND (
                       CASE WHEN f.q_end_digit
                            THEN (f.w || ' ') LIKE (f.q_words || ' %')
                            ELSE f.w LIKE f.q_words || '%'
                       END
                    )) THEN 4
               WHEN (f.q_has_cjk AND f.c LIKE '%' || f.q_compact || '%'
                     AND (NOT f.q_end_digit OR f.c ~ (f.q_compact || '([^0-9]|$)')))
                 OR (NOT f.q_has_cjk AND (
                       CASE WHEN f.q_end_digit
                            THEN (' ' || f.w || ' ') LIKE ('% ' || f.q_words || ' %')
                            ELSE (' ' || f.w) LIKE ('% ' || f.q_words || '%')
                       END
                    )) THEN 3
               WHEN position(' ' IN f.q_words) > 0
                 AND NOT EXISTS (
                     SELECT 1
                     FROM unnest(string_to_array(f.q_words, ' ')) AS tok
                     WHERE NOT (
                         CASE
                             WHEN tok ~ '^[0-9]+$' THEN (' ' || f.w || ' ') LIKE ('% ' || tok || ' %')
                             WHEN tok ~ '^[a-z]+$' THEN (' ' || f.w) LIKE ('% ' || tok || '%')
                             ELSE f.c LIKE '%' || tok || '%'
                         END
                     )
                 ) THEN 2
               ELSE 0
           END AS tier,
           f.field_rank,
           ((' ' || f.w || ' ') LIKE ('% ' || f.q_words || ' %')) AS whole_word,
           LEAST(1.0::real, char_length(f.q_compact)::real / GREATEST(char_length(f.c), 1)::real) AS coverage,
           char_length(f.c) AS field_len
    FROM matched_fields f
),
ranked AS (
    SELECT DISTINCT ON (id)
           id,
           series_id,
           number,
           type,
           title,
           original_title,
           year,
           year_matched,
           tier,
           field_rank,
           whole_word,
           coverage,
           field_len
    FROM hits
    WHERE tier > 0
    ORDER BY id,
             year_matched DESC,
             tier DESC,
             field_rank ASC,
             whole_word DESC,
             coverage DESC,
             field_len ASC
)
SELECT id, number, type, title, original_title, year
FROM ranked
WHERE sqlc.narg(episode)::int IS NULL
   OR EXISTS (SELECT 1 FROM episodes e WHERE e.season_id = ranked.id AND e.number = sqlc.narg(episode)::int)
ORDER BY year_matched DESC,
         tier DESC,
         field_rank ASC,
         whole_word DESC,
         coverage DESC,
         field_len ASC,
         EXISTS (
             SELECT 1
             FROM seasons se2
             JOIN episodes e ON e.season_id = se2.id
             JOIN bindings b ON b.episode_id = e.id
             WHERE se2.series_id = ranked.series_id
         ) DESC,
         year DESC NULLS LAST,
         series_id ASC,
         (number = 0) ASC,
         number ASC
LIMIT sqlc.arg(max_rows);

-- name: SearchSeasonsFuzzy :many
-- 弹弹 API 零命中兜底搜索：仅在主路径 0 命中时由 Go 传入无空格且 ≥4 字符的变体调用，
-- 直接采用 PostgreSQL pg_trgm 原生 % / <% 运算符（默认阈值 0.30 / 0.60）走表达式 GIN 索引，无手调小数阈值；
-- 同时校验数字序列一致以防 "星海旅人2" 误把第 1 季当错别字召回。
WITH variants AS (
    SELECT q_compact,
           trim(regexp_replace(q_compact, '[^0-9]+', ' ', 'g')) AS q_digits,
           q_req_tv_season,
           q_req_year,
           q_prefer_year
    FROM (
        SELECT unnest(@q_compacts::text[]) AS q_compact,
               unnest(@q_req_tv_seasons::int[]) AS q_req_tv_season,
               unnest(@q_req_years::int[]) AS q_req_year,
               unnest(@q_prefer_years::int[]) AS q_prefer_year
    ) raw_v
),
scoped AS NOT MATERIALIZED (
    SELECT se.id,
           se.series_id,
           se.number,
           s.type,
           s.title,
           s.original_title,
           s.year,
           s.search_title,
           s.search_original_title
    FROM seasons se
    JOIN series s ON s.id = se.series_id
    WHERE (sqlc.narg(tmdb_id)::bigint IS NULL OR s.tmdb_id = sqlc.narg(tmdb_id)::bigint)
      AND (sqlc.narg(series_type)::text IS NULL OR s.type = sqlc.narg(series_type)::text)
      AND (sqlc.narg(season)::int IS NULL OR se.number = sqlc.narg(season)::int)
      AND (NOT sqlc.arg(exclude_special)::boolean OR se.number <> 0)
),
fuzzy_candidates AS (
    SELECT b.id, b.series_id, b.number, b.type, b.title, b.original_title, b.year,
           0::int AS field_rank, b.search_title AS w, replace(b.search_title, ' ', '') AS c,
           v.q_compact, v.q_digits, v.q_prefer_year
    FROM scoped b
    JOIN variants v ON b.search_title <> ''
      AND (v.q_req_tv_season = 0 OR (b.type = 'tv' AND b.number = v.q_req_tv_season))
      AND (v.q_req_year = 0 OR b.year = v.q_req_year)
      AND (v.q_compact % replace(b.search_title, ' ', '') OR v.q_compact <% replace(b.search_title, ' ', ''))
    UNION ALL
    SELECT b.id, b.series_id, b.number, b.type, b.title, b.original_title, b.year,
           1::int, b.search_original_title, replace(b.search_original_title, ' ', ''),
           v.q_compact, v.q_digits, v.q_prefer_year
    FROM scoped b
    JOIN variants v ON b.search_original_title <> ''
      AND (v.q_req_tv_season = 0 OR (b.type = 'tv' AND b.number = v.q_req_tv_season))
      AND (v.q_req_year = 0 OR b.year = v.q_req_year)
      AND (v.q_compact % replace(b.search_original_title, ' ', '') OR v.q_compact <% replace(b.search_original_title, ' ', ''))
),
fuzzy_hits AS (
    SELECT f.id,
           f.series_id,
           f.number,
           f.type,
           f.title,
           f.original_title,
           f.year,
           COALESCE(f.q_prefer_year > 0 AND f.year = f.q_prefer_year, false) AS year_matched,
           f.field_rank,
           similarity(f.q_compact, f.c)::real AS sim_c,
           word_similarity(f.q_compact, f.c)::real AS wsim_c,
           char_length(f.c) AS field_len
    FROM fuzzy_candidates f
    WHERE (CASE WHEN f.q_digits = '' THEN f.w !~ '[0-9]' ELSE trim(regexp_replace(f.w, '[^0-9]+', ' ', 'g')) = f.q_digits END)
      AND char_length(f.q_compact) <= char_length(f.c) + 1
),
ranked AS (
    SELECT DISTINCT ON (id)
           id,
           series_id,
           number,
           type,
           title,
           original_title,
           year,
           year_matched,
           field_rank,
           sim_c,
           wsim_c,
           field_len
    FROM fuzzy_hits
    ORDER BY id,
             year_matched DESC,
             sim_c DESC,
             wsim_c DESC,
             field_rank ASC,
             field_len ASC
)
SELECT id, number, type, title, original_title, year
FROM ranked
WHERE sqlc.narg(episode)::int IS NULL
   OR EXISTS (SELECT 1 FROM episodes e WHERE e.season_id = ranked.id AND e.number = sqlc.narg(episode)::int)
ORDER BY year_matched DESC,
         sim_c DESC,
         wsim_c DESC,
         field_rank ASC,
         field_len ASC,
         EXISTS (
             SELECT 1
             FROM seasons se2
             JOIN episodes e ON e.season_id = se2.id
             JOIN bindings b ON b.episode_id = e.id
             WHERE se2.series_id = ranked.series_id
         ) DESC,
         year DESC NULLS LAST,
         series_id ASC,
         (number = 0) ASC,
         number ASC
LIMIT sqlc.arg(max_rows);

-- name: GetSeason :one
-- 弹弹 API 的作品详情：一季连同所属剧的类型、剧名、原名和年份。季不存在时没有行。
SELECT se.id, se.number, s.type, s.title, s.original_title, s.year
FROM seasons se
JOIN series s ON s.id = se.series_id
WHERE se.id = $1;

-- name: ListEpisodesBySeasons :many
-- 搜索结果、作品详情里各季的集，按季、集号排序，每行带着这一季的总集数。
-- 给了 number 时只要这个集号的集（按集号搜索、识别），总集数仍是全部的集。
SELECT id, season_id, number, title, episode_count
FROM (SELECT id, season_id, number, title, count(*) OVER (PARTITION BY season_id) AS episode_count
      FROM episodes
      WHERE season_id = ANY (sqlc.arg(season_ids)::bigint[])) e
WHERE sqlc.narg(number)::int IS NULL OR number = sqlc.narg(number)::int
ORDER BY season_id, number;
