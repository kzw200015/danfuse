-- +goose Up
-- 系统设置分表存储（11 张新表，复用既有 ch_convert_settings）：
-- 不在迁移阶段插入默认行，由服务正常启动时的 Bootstrap 逐组按行存在判定完成老用户自动迁移或新用户默认值写入，
-- 避免 -migrate-only 提前写默认值破坏随后主容器的老用户自动迁移。

CREATE TABLE dandanplay_settings (
    id         smallint    PRIMARY KEY CHECK (id = 1),
    token      text        NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL
);

CREATE TABLE sync_settings (
    id          smallint    PRIMARY KEY CHECK (id = 1),
    interval_ms bigint      NOT NULL CHECK (interval_ms >= 0),
    keep_runs   integer     NOT NULL CHECK (keep_runs >= 1),
    updated_at  timestamptz NOT NULL
);

CREATE TABLE follow_settings (
    id                smallint    PRIMARY KEY CHECK (id = 1),
    scan_interval_ms  bigint      NOT NULL CHECK (scan_interval_ms > 0),
    check_interval_ms bigint      NOT NULL CHECK (check_interval_ms > 0),
    updated_at        timestamptz NOT NULL
);

CREATE TABLE scheduled_fetch_settings (
    id          smallint    PRIMARY KEY CHECK (id = 1),
    interval_ms bigint      NOT NULL CHECK (interval_ms > 0),
    window_ms   bigint      NOT NULL CHECK (window_ms >= 0),
    updated_at  timestamptz NOT NULL
);

CREATE TABLE danmaku_file_settings (
    id                   smallint    PRIMARY KEY CHECK (id = 1),
    max_files            integer     NOT NULL CHECK (max_files >= 1),
    max_file_mb          bigint      NOT NULL CHECK (max_file_mb >= 1),
    max_upload_mb        bigint      NOT NULL CHECK (max_upload_mb >= 1),
    season_max_files     integer     NOT NULL CHECK (season_max_files >= 1),
    season_max_upload_mb bigint      NOT NULL CHECK (season_max_upload_mb >= 1),
    updated_at           timestamptz NOT NULL
);

-- 目录源采用主表 + 种类子表结构（复合外键守住形态一致），预留未来扩展多形态与多实例的演进路径。
CREATE TABLE catalog_source_settings (
    id         bigint      PRIMARY KEY CHECK (id = 1),
    kind       text        NOT NULL CHECK (kind IN ('', 'jellyfin')),
    updated_at timestamptz NOT NULL,
    UNIQUE (id, kind)
);

CREATE TABLE catalog_source_jellyfin_settings (
    catalog_source_id bigint      PRIMARY KEY,
    kind              text        NOT NULL DEFAULT 'jellyfin' CHECK (kind = 'jellyfin'),
    url               text        NOT NULL CHECK (url <> ''),
    public_url        text        NOT NULL DEFAULT '',
    api_key           text        NOT NULL CHECK (api_key <> ''),
    libraries         text[]      NOT NULL
        CHECK (cardinality(libraries) >= 1)
        CHECK (array_ndims(libraries) = 1 AND array_position(libraries, NULL::text) IS NULL AND array_position(libraries, ''::text) IS NULL),
    list_timeout_ms   bigint      NOT NULL CHECK (list_timeout_ms > 0),
    poster_timeout_ms bigint      NOT NULL CHECK (poster_timeout_ms > 0),
    updated_at        timestamptz NOT NULL,
    FOREIGN KEY (catalog_source_id, kind) REFERENCES catalog_source_settings (id, kind) ON DELETE CASCADE
);

CREATE TABLE source_bilibili_settings (
    id                  smallint         PRIMARY KEY CHECK (id = 1),
    sessdata            text             NOT NULL DEFAULT '',
    requests_per_second double precision NOT NULL CHECK (requests_per_second > 0 AND requests_per_second < 'Infinity'::double precision),
    burst               integer          NOT NULL CHECK (burst >= 1),
    fetch_concurrency   integer          NOT NULL CHECK (fetch_concurrency >= 1),
    request_timeout_ms  bigint           NOT NULL CHECK (request_timeout_ms > 0),
    updated_at          timestamptz      NOT NULL
);

CREATE TABLE source_bahamut_settings (
    id                  smallint         PRIMARY KEY CHECK (id = 1),
    requests_per_second double precision NOT NULL CHECK (requests_per_second > 0 AND requests_per_second < 'Infinity'::double precision),
    burst               integer          NOT NULL CHECK (burst >= 1),
    request_timeout_ms  bigint           NOT NULL CHECK (request_timeout_ms > 0),
    proxy               text             NOT NULL DEFAULT '',
    updated_at          timestamptz      NOT NULL
);

CREATE TABLE source_animeko_settings (
    id            smallint    PRIMARY KEY CHECK (id = 1),
    base_url      text        NOT NULL CHECK (base_url <> ''),
    rate_limit_ms bigint      NOT NULL CHECK (rate_limit_ms > 0),
    proxy         text        NOT NULL DEFAULT '',
    updated_at    timestamptz NOT NULL
);

CREATE TABLE source_dandanplay_settings (
    id            smallint    PRIMARY KEY CHECK (id = 1),
    app_id        text        NOT NULL DEFAULT '',
    app_secret    text        NOT NULL DEFAULT '',
    with_related  boolean     NOT NULL DEFAULT true,
    base_url      text        NOT NULL CHECK (base_url <> ''),
    rate_limit_ms bigint      NOT NULL CHECK (rate_limit_ms > 0),
    proxy         text        NOT NULL DEFAULT '',
    updated_at    timestamptz NOT NULL
);

-- +goose Down
DROP TABLE source_dandanplay_settings;
DROP TABLE source_animeko_settings;
DROP TABLE source_bahamut_settings;
DROP TABLE source_bilibili_settings;
DROP TABLE catalog_source_jellyfin_settings;
DROP TABLE catalog_source_settings;
DROP TABLE danmaku_file_settings;
DROP TABLE scheduled_fetch_settings;
DROP TABLE follow_settings;
DROP TABLE sync_settings;
DROP TABLE dandanplay_settings;
