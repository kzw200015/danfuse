-- 由 go run ./cmd/dev schema 根据 db/migrations 生成，不要手改。表结构以迁移为准，这里只用来查看。

CREATE SEQUENCE lease_tokens;

CREATE TABLE blocked_words (
    id         bigint                   GENERATED ALWAYS AS IDENTITY,
    kind       text                     NOT NULL,
    pattern    text                     NOT NULL,
    dedup_key  text                     NOT NULL,
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    CONSTRAINT blocked_words_pkey PRIMARY KEY (id),
    CONSTRAINT blocked_words_kind_dedup_key_key UNIQUE (kind, dedup_key),
    CONSTRAINT blocked_words_kind_check CHECK (kind = ANY (ARRAY['keyword'::text, 'regex'::text]))
);

CREATE TABLE ch_convert_settings (
    id         smallint                 NOT NULL,
    updated_at timestamp with time zone NOT NULL DEFAULT now(),
    mode       text                     NOT NULL DEFAULT 'follow'::text,
    CONSTRAINT ch_convert_settings_pkey PRIMARY KEY (id),
    CONSTRAINT ch_convert_settings_id_check CHECK (id = 1),
    CONSTRAINT ch_convert_settings_mode_check CHECK (mode = ANY (ARRAY['follow'::text, 'none'::text, 'simplified'::text, 'traditional'::text]))
);

CREATE TABLE file_sets (
    id         bigint                   GENERATED ALWAYS AS IDENTITY,
    file_count integer                  NOT NULL DEFAULT 0,
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    CONSTRAINT file_sets_pkey PRIMARY KEY (id),
    CONSTRAINT file_sets_file_count_check CHECK (file_count >= 0)
);

CREATE TABLE images (
    id           bigint                   GENERATED ALWAYS AS IDENTITY,
    content_type text                     NOT NULL,
    data         bytea                    NOT NULL,
    sha256       bytea                    NOT NULL,
    created_at   timestamp with time zone NOT NULL DEFAULT now(),
    CONSTRAINT images_pkey PRIMARY KEY (id)
);

CREATE TABLE leases (
    key        text                     NOT NULL,
    token      bigint                   NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT leases_pkey PRIMARY KEY (key)
);

CREATE TABLE sync_runs (
    id               bigint                   GENERATED ALWAYS AS IDENTITY,
    trigger          text                     NOT NULL,
    status           text                     NOT NULL,
    started_at       timestamp with time zone NOT NULL DEFAULT now(),
    finished_at      timestamp with time zone,
    total            integer,
    done             integer                  NOT NULL DEFAULT 0,
    created_series   integer                  NOT NULL DEFAULT 0,
    created_seasons  integer                  NOT NULL DEFAULT 0,
    created_episodes integer                  NOT NULL DEFAULT 0,
    warnings         jsonb                    NOT NULL DEFAULT '[]'::jsonb,
    warning_count    integer                  NOT NULL DEFAULT 0,
    error            text,
    CONSTRAINT sync_runs_pkey PRIMARY KEY (id),
    CONSTRAINT sync_runs_status_check CHECK (status = ANY (ARRAY['running'::text, 'succeeded'::text, 'failed'::text, 'interrupted'::text])),
    CONSTRAINT sync_runs_trigger_check CHECK (trigger = ANY (ARRAY['manual'::text, 'schedule'::text]))
);

CREATE TABLE file_set_files (
    id          bigint                   GENERATED ALWAYS AS IDENTITY,
    file_set_id bigint                   NOT NULL,
    name        text                     NOT NULL,
    sha256      bytea                    NOT NULL,
    size        integer                  NOT NULL,
    content     bytea                    NOT NULL,
    uploaded_at timestamp with time zone,
    CONSTRAINT file_set_files_pkey PRIMARY KEY (id),
    CONSTRAINT file_set_files_file_set_id_sha256_key UNIQUE (file_set_id, sha256),
    CONSTRAINT file_set_files_file_set_id_fkey FOREIGN KEY (file_set_id) REFERENCES file_sets(id) ON DELETE CASCADE
);

CREATE TABLE series (
    id                bigint                   GENERATED ALWAYS AS IDENTITY,
    type              text                     NOT NULL,
    title             text                     NOT NULL,
    original_title    text,
    year              integer,
    created_at        timestamp with time zone NOT NULL DEFAULT now(),
    updated_at        timestamp with time zone NOT NULL DEFAULT now(),
    poster_image_id   bigint,
    tmdb_id           bigint,
    catalog_source_id text,
    premiere_date     date,
    CONSTRAINT series_pkey PRIMARY KEY (id),
    CONSTRAINT series_poster_image_id_key UNIQUE (poster_image_id),
    CONSTRAINT series_type_tmdb_id_key UNIQUE (type, tmdb_id),
    CONSTRAINT series_tmdb_id_check CHECK (tmdb_id > 0),
    CONSTRAINT series_type_check CHECK (type = ANY (ARRAY['tv'::text, 'movie'::text])),
    CONSTRAINT series_poster_image_id_fkey FOREIGN KEY (poster_image_id) REFERENCES images(id)
);
CREATE UNIQUE INDEX series_natural_key_idx ON series (type, title, year) NULLS NOT DISTINCT WHERE tmdb_id IS NULL;

CREATE TABLE seasons (
    id            bigint                   GENERATED ALWAYS AS IDENTITY,
    series_id     bigint                   NOT NULL,
    number        integer                  NOT NULL,
    title         text,
    created_at    timestamp with time zone NOT NULL DEFAULT now(),
    updated_at    timestamp with time zone NOT NULL DEFAULT now(),
    search_vector tsvector                 NOT NULL DEFAULT ''::tsvector,
    CONSTRAINT seasons_pkey PRIMARY KEY (id),
    CONSTRAINT seasons_series_id_number_key UNIQUE (series_id, number),
    CONSTRAINT seasons_number_check CHECK (number >= 0),
    CONSTRAINT seasons_series_id_fkey FOREIGN KEY (series_id) REFERENCES series(id) ON DELETE CASCADE
);
CREATE INDEX seasons_search_vector_idx ON seasons USING gin (search_vector);

CREATE TABLE episodes (
    id         bigint                   GENERATED ALWAYS AS IDENTITY,
    season_id  bigint                   NOT NULL,
    number     integer                  NOT NULL,
    title      text,
    duration   integer,
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    updated_at timestamp with time zone NOT NULL DEFAULT now(),
    CONSTRAINT episodes_pkey PRIMARY KEY (id),
    CONSTRAINT episodes_season_id_number_key UNIQUE (season_id, number),
    CONSTRAINT episodes_number_check CHECK (number >= 0),
    CONSTRAINT episodes_season_id_fkey FOREIGN KEY (season_id) REFERENCES seasons(id) ON DELETE CASCADE
);

CREATE TABLE season_bindings (
    id               bigint                   GENERATED ALWAYS AS IDENTITY,
    season_id        bigint                   NOT NULL,
    title            text                     NOT NULL,
    mapping_from     integer                  NOT NULL,
    mapping_to       integer                  NOT NULL,
    created_at       timestamp with time zone NOT NULL DEFAULT now(),
    episode_patterns text[]                   NOT NULL,
    kind             text                     NOT NULL DEFAULT 'collection'::text,
    CONSTRAINT season_bindings_pkey PRIMARY KEY (id),
    CONSTRAINT season_bindings_id_kind_key UNIQUE (id, kind),
    CONSTRAINT season_bindings_episode_patterns_check CHECK (cardinality(episode_patterns) >= 1),
    CONSTRAINT season_bindings_kind_check CHECK (kind = ANY (ARRAY['collection'::text, 'folder'::text])),
    CONSTRAINT season_bindings_mapping_from_check CHECK (mapping_from >= 0),
    CONSTRAINT season_bindings_mapping_to_check CHECK (mapping_to >= 0),
    CONSTRAINT season_bindings_season_id_fkey FOREIGN KEY (season_id) REFERENCES seasons(id) ON DELETE CASCADE
);
CREATE INDEX season_bindings_season_id_idx ON season_bindings (season_id);

CREATE TABLE bindings (
    id                bigint                   GENERATED ALWAYS AS IDENTITY,
    episode_id        bigint                   NOT NULL,
    "offset"          double precision         NOT NULL DEFAULT 0,
    content_version   integer                  NOT NULL DEFAULT 0,
    danmaku_count     integer                  NOT NULL DEFAULT 0,
    title             text                     NOT NULL,
    created_at        timestamp with time zone NOT NULL DEFAULT now(),
    season_binding_id bigint,
    kind              text                     NOT NULL,
    max_time_ms       integer                  NOT NULL DEFAULT 0,
    CONSTRAINT bindings_pkey PRIMARY KEY (id),
    CONSTRAINT bindings_id_episode_id_kind_key UNIQUE (id, episode_id, kind),
    CONSTRAINT bindings_id_kind_key UNIQUE (id, kind),
    CONSTRAINT bindings_season_binding_id_episode_id_key UNIQUE (season_binding_id, episode_id),
    CONSTRAINT bindings_kind_check CHECK (kind = ANY (ARRAY['remote'::text, 'file'::text])),
    CONSTRAINT bindings_episode_id_fkey FOREIGN KEY (episode_id) REFERENCES episodes(id) ON DELETE CASCADE,
    CONSTRAINT bindings_season_binding_id_fkey FOREIGN KEY (season_binding_id) REFERENCES season_bindings(id) ON DELETE CASCADE
);
CREATE INDEX bindings_episode_id_idx ON bindings (episode_id);

CREATE TABLE season_binding_collections (
    season_binding_id bigint                   NOT NULL,
    kind              text                     NOT NULL DEFAULT 'collection'::text,
    adapter           text                     NOT NULL,
    ref               jsonb                    NOT NULL,
    link              text,
    numbered_by_rule  boolean                  NOT NULL,
    follow            boolean                  NOT NULL DEFAULT true,
    status            text                     NOT NULL DEFAULT 'active'::text,
    last_error        text,
    last_checked_at   timestamp with time zone,
    CONSTRAINT season_binding_collections_pkey PRIMARY KEY (season_binding_id),
    CONSTRAINT season_binding_collections_kind_check CHECK (kind = 'collection'::text),
    CONSTRAINT season_binding_collections_status_check CHECK (status = ANY (ARRAY['active'::text, 'dead'::text])),
    CONSTRAINT season_binding_collections_season_binding_id_kind_fkey FOREIGN KEY (season_binding_id, kind) REFERENCES season_bindings(id, kind) ON DELETE CASCADE
);

CREATE TABLE season_binding_folder_entries (
    id                bigint  GENERATED ALWAYS AS IDENTITY,
    season_binding_id bigint  NOT NULL,
    kind              text    NOT NULL DEFAULT 'folder'::text,
    label             text    NOT NULL,
    "position"        integer NOT NULL,
    file_set_id       bigint  NOT NULL,
    CONSTRAINT season_binding_folder_entries_pkey PRIMARY KEY (id),
    CONSTRAINT season_binding_folder_entries_file_set_id_key UNIQUE (file_set_id),
    CONSTRAINT season_binding_folder_entries_season_binding_id_label_key UNIQUE (season_binding_id, label),
    CONSTRAINT season_binding_folder_entries_kind_check CHECK (kind = 'folder'::text),
    CONSTRAINT season_binding_folder_entries_file_set_id_fkey FOREIGN KEY (file_set_id) REFERENCES file_sets(id) ON DELETE RESTRICT,
    CONSTRAINT season_binding_folder_entries_season_binding_id_kind_fkey FOREIGN KEY (season_binding_id, kind) REFERENCES season_bindings(id, kind) ON DELETE CASCADE
);

CREATE TABLE binding_file_sources (
    binding_id  bigint NOT NULL,
    kind        text   NOT NULL DEFAULT 'file'::text,
    file_set_id bigint NOT NULL,
    CONSTRAINT binding_file_sources_pkey PRIMARY KEY (binding_id),
    CONSTRAINT binding_file_sources_kind_check CHECK (kind = 'file'::text),
    CONSTRAINT binding_file_sources_binding_id_kind_fkey FOREIGN KEY (binding_id, kind) REFERENCES bindings(id, kind) ON DELETE CASCADE,
    CONSTRAINT binding_file_sources_file_set_id_fkey FOREIGN KEY (file_set_id) REFERENCES file_sets(id) ON DELETE RESTRICT
);
CREATE INDEX binding_file_sources_file_set_id_idx ON binding_file_sources (file_set_id);

CREATE TABLE binding_remotes (
    binding_id         bigint                   NOT NULL,
    episode_id         bigint                   NOT NULL,
    kind               text                     NOT NULL DEFAULT 'remote'::text,
    adapter            text                     NOT NULL,
    ref                jsonb                    NOT NULL,
    duration           integer,
    status             text                     NOT NULL DEFAULT 'active'::text,
    last_fetched_at    timestamp with time zone,
    fetch_attempted_at timestamp with time zone,
    created_at         timestamp with time zone NOT NULL,
    CONSTRAINT binding_remotes_pkey PRIMARY KEY (binding_id),
    CONSTRAINT binding_remotes_episode_id_adapter_ref_key UNIQUE (episode_id, adapter, ref),
    CONSTRAINT binding_remotes_duration_check CHECK (duration IS NULL OR duration >= 0),
    CONSTRAINT binding_remotes_kind_check CHECK (kind = 'remote'::text),
    CONSTRAINT binding_remotes_status_check CHECK (status = ANY (ARRAY['active'::text, 'dead'::text])),
    CONSTRAINT binding_remotes_binding_id_episode_id_kind_fkey FOREIGN KEY (binding_id, episode_id, kind) REFERENCES bindings(id, episode_id, kind) ON DELETE CASCADE
);
CREATE INDEX binding_remotes_created_at_idx ON binding_remotes (created_at);

CREATE TABLE danmaku (
    binding_id bigint   NOT NULL,
    source_id  text     NOT NULL,
    time_ms    integer  NOT NULL,
    mode       smallint NOT NULL,
    color      integer  NOT NULL,
    text       text     NOT NULL,
    platform   text     NOT NULL DEFAULT ''::text,
    CONSTRAINT danmaku_pkey PRIMARY KEY (binding_id, platform, source_id),
    CONSTRAINT danmaku_color_check CHECK (color >= 0 AND color <= 16777215),
    CONSTRAINT danmaku_binding_id_fkey FOREIGN KEY (binding_id) REFERENCES bindings(id) ON DELETE CASCADE
);

CREATE TABLE season_binding_collection_items (
    season_binding_id bigint                   NOT NULL,
    ref               jsonb                    NOT NULL,
    "position"        integer                  NOT NULL,
    number            integer,
    label             text                     NOT NULL,
    last_error        text,
    last_error_at     timestamp with time zone,
    CONSTRAINT season_binding_collection_items_pkey PRIMARY KEY (season_binding_id, ref),
    CONSTRAINT season_binding_collection_items_season_binding_id_fkey FOREIGN KEY (season_binding_id) REFERENCES season_binding_collections(season_binding_id) ON DELETE CASCADE
);
