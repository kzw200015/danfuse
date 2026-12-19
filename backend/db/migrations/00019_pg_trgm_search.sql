-- +goose Up
-- 弹弹 API 搜索切换为 PostgreSQL 官方内置 pg_trgm 扩展 + 规范化纯文本列，替代手写 tsvector 搜索列。
CREATE EXTENSION IF NOT EXISTS pg_trgm;

DROP INDEX IF EXISTS seasons_search_vector_idx;
ALTER TABLE seasons DROP COLUMN IF EXISTS search_vector;

ALTER TABLE series
    ADD COLUMN search_title TEXT NOT NULL DEFAULT '',
    ADD COLUMN search_original_title TEXT NOT NULL DEFAULT '';
ALTER TABLE seasons
    ADD COLUMN search_title TEXT NOT NULL DEFAULT '';

-- 用表达式 GIN 索引覆盖去空格紧凑形态，避免在表行中额外维护生成列；可空列用部分索引减少写放大。
CREATE INDEX series_search_title_compact_trgm_idx
    ON series USING GIN (replace(search_title, ' ', '') gin_trgm_ops);
CREATE INDEX series_search_original_title_compact_trgm_idx
    ON series USING GIN (replace(search_original_title, ' ', '') gin_trgm_ops)
    WHERE search_original_title <> '';
CREATE INDEX seasons_search_title_compact_trgm_idx
    ON seasons USING GIN (replace(search_title, ' ', '') gin_trgm_ops)
    WHERE search_title <> '';

-- +goose Down
DROP INDEX IF EXISTS seasons_search_title_compact_trgm_idx;
DROP INDEX IF EXISTS series_search_original_title_compact_trgm_idx;
DROP INDEX IF EXISTS series_search_title_compact_trgm_idx;

ALTER TABLE seasons
    DROP COLUMN IF EXISTS search_title;
ALTER TABLE series
    DROP COLUMN IF EXISTS search_original_title,
    DROP COLUMN IF EXISTS search_title;

ALTER TABLE seasons ADD COLUMN IF NOT EXISTS search_vector TSVECTOR NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS seasons_search_vector_idx ON seasons USING GIN (search_vector);
