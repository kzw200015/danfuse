-- +goose Up
-- 1. series 记录目录源的海报标记，同步时标记未变则跳过海报下载。
ALTER TABLE series
    ADD COLUMN poster_tag text NOT NULL DEFAULT '';

-- 2. season_bindings 记录默认偏移，新建或替换槽位绑定时自动继承。
ALTER TABLE season_bindings
    ADD COLUMN default_offset double precision NOT NULL DEFAULT 0
        CHECK (default_offset >= -86400 AND default_offset <= 86400);

-- 3. season_binding_collections 持久化合集完结状态与限流短退避截止时间。
ALTER TABLE season_binding_collections
    ADD COLUMN finished    boolean NOT NULL DEFAULT false,
    ADD COLUMN retry_after timestamptz;

-- 4. binding_remotes 持久化最近一次拉取失败原因、连续无新增定时拉取次数与限流短退避截止时间。
ALTER TABLE binding_remotes
    ADD COLUMN last_error                text,
    ADD COLUMN consecutive_empty_fetches smallint NOT NULL DEFAULT 0
        CHECK (consecutive_empty_fetches >= 0),
    ADD COLUMN retry_after               timestamptz;

-- +goose Down
ALTER TABLE binding_remotes
    DROP COLUMN retry_after,
    DROP COLUMN consecutive_empty_fetches,
    DROP COLUMN last_error;

ALTER TABLE season_binding_collections
    DROP COLUMN retry_after,
    DROP COLUMN finished;

ALTER TABLE season_bindings
    DROP COLUMN default_offset;

ALTER TABLE series
    DROP COLUMN poster_tag;
