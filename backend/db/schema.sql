-- 由 go run ./cmd/dev schema 根据 db/migrations 生成，不要手改。表结构以迁移为准，这里只用来查看。

CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

COMMENT ON EXTENSION pg_trgm IS 'text similarity measurement and index searching based on trigrams';

CREATE TABLE public.binding_file_sources (
    binding_id bigint NOT NULL,
    kind text DEFAULT 'file'::text NOT NULL,
    file_set_id bigint NOT NULL,
    CONSTRAINT binding_file_sources_kind_check CHECK ((kind = 'file'::text))
);

CREATE TABLE public.binding_remotes (
    binding_id bigint NOT NULL,
    episode_id bigint NOT NULL,
    kind text DEFAULT 'remote'::text NOT NULL,
    adapter text NOT NULL,
    ref jsonb NOT NULL,
    duration integer,
    status text DEFAULT 'active'::text NOT NULL,
    last_fetched_at timestamp with time zone NOT NULL,
    fetch_attempted_at timestamp with time zone NOT NULL,
    last_error text,
    consecutive_empty_fetches smallint DEFAULT 0 NOT NULL,
    retry_after timestamp with time zone,
    CONSTRAINT binding_remotes_adapter_check CHECK ((adapter <> ''::text)),
    CONSTRAINT binding_remotes_consecutive_empty_fetches_check CHECK ((consecutive_empty_fetches >= 0)),
    CONSTRAINT binding_remotes_duration_check CHECK (((duration IS NULL) OR (duration >= 0))),
    CONSTRAINT binding_remotes_kind_check CHECK ((kind = 'remote'::text)),
    CONSTRAINT binding_remotes_status_check CHECK ((status = ANY (ARRAY['active'::text, 'dead'::text])))
);

CREATE TABLE public.bindings (
    id bigint NOT NULL,
    episode_id bigint NOT NULL,
    content_version integer DEFAULT 0 NOT NULL,
    danmaku_count integer DEFAULT 0 NOT NULL,
    title text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    season_binding_id bigint,
    kind text NOT NULL,
    max_time_ms integer DEFAULT 0 NOT NULL,
    offset_ms integer DEFAULT 0 NOT NULL,
    CONSTRAINT bindings_content_version_check CHECK ((content_version >= 0)),
    CONSTRAINT bindings_danmaku_count_check CHECK ((danmaku_count >= 0)),
    CONSTRAINT bindings_kind_check CHECK ((kind = ANY (ARRAY['remote'::text, 'file'::text]))),
    CONSTRAINT bindings_max_time_ms_check CHECK ((max_time_ms >= 0)),
    CONSTRAINT bindings_offset_ms_check CHECK (((offset_ms >= '-86400000'::integer) AND (offset_ms <= 86400000)))
);

ALTER TABLE public.bindings ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.bindings_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.blocked_words (
    id bigint NOT NULL,
    kind text NOT NULL,
    pattern text NOT NULL,
    dedup_key text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT blocked_words_dedup_key_check CHECK ((dedup_key <> ''::text)),
    CONSTRAINT blocked_words_kind_check CHECK ((kind = ANY (ARRAY['keyword'::text, 'regex'::text]))),
    CONSTRAINT blocked_words_pattern_check CHECK ((pattern <> ''::text))
);

ALTER TABLE public.blocked_words ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.blocked_words_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.catalog_source_jellyfin_settings (
    catalog_source_id bigint NOT NULL,
    kind text DEFAULT 'jellyfin'::text NOT NULL,
    url text NOT NULL,
    public_url text DEFAULT ''::text NOT NULL,
    api_key text NOT NULL,
    libraries text[] NOT NULL,
    list_timeout_ms bigint NOT NULL,
    poster_timeout_ms bigint NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT catalog_source_jellyfin_settings_api_key_check CHECK ((api_key <> ''::text)),
    CONSTRAINT catalog_source_jellyfin_settings_kind_check CHECK ((kind = 'jellyfin'::text)),
    CONSTRAINT catalog_source_jellyfin_settings_libraries_check CHECK ((cardinality(libraries) >= 1)),
    CONSTRAINT catalog_source_jellyfin_settings_libraries_check1 CHECK (((array_ndims(libraries) = 1) AND (array_position(libraries, NULL::text) IS NULL) AND (array_position(libraries, ''::text) IS NULL))),
    CONSTRAINT catalog_source_jellyfin_settings_list_timeout_ms_check CHECK ((list_timeout_ms > 0)),
    CONSTRAINT catalog_source_jellyfin_settings_poster_timeout_ms_check CHECK ((poster_timeout_ms > 0)),
    CONSTRAINT catalog_source_jellyfin_settings_url_check CHECK ((url <> ''::text))
);

CREATE TABLE public.catalog_source_settings (
    id bigint NOT NULL,
    kind text NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT catalog_source_settings_id_check CHECK ((id = 1)),
    CONSTRAINT catalog_source_settings_kind_check CHECK ((kind = ANY (ARRAY[''::text, 'jellyfin'::text])))
);

CREATE TABLE public.ch_convert_settings (
    id smallint NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    mode text DEFAULT 'follow'::text NOT NULL,
    CONSTRAINT ch_convert_settings_id_check CHECK ((id = 1)),
    CONSTRAINT ch_convert_settings_mode_check CHECK ((mode = ANY (ARRAY['follow'::text, 'none'::text, 'simplified'::text, 'traditional'::text])))
);

CREATE TABLE public.dandanplay_settings (
    id smallint NOT NULL,
    token text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT dandanplay_settings_id_check CHECK ((id = 1))
);

CREATE TABLE public.danmaku (
    binding_id bigint NOT NULL,
    source_id text NOT NULL,
    time_ms integer NOT NULL,
    mode smallint NOT NULL,
    color integer NOT NULL,
    text text NOT NULL,
    platform text DEFAULT ''::text NOT NULL,
    CONSTRAINT danmaku_color_check CHECK (((color >= 0) AND (color <= 16777215))),
    CONSTRAINT danmaku_mode_check CHECK ((mode = ANY (ARRAY[1, 4, 5, 6]))),
    CONSTRAINT danmaku_source_id_check CHECK ((source_id <> ''::text))
);

CREATE TABLE public.danmaku_file_settings (
    id smallint NOT NULL,
    max_files integer NOT NULL,
    max_file_mb bigint NOT NULL,
    max_upload_mb bigint NOT NULL,
    season_max_files integer NOT NULL,
    season_max_upload_mb bigint NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT danmaku_file_settings_id_check CHECK ((id = 1)),
    CONSTRAINT danmaku_file_settings_max_file_mb_check CHECK ((max_file_mb >= 1)),
    CONSTRAINT danmaku_file_settings_max_files_check CHECK ((max_files >= 1)),
    CONSTRAINT danmaku_file_settings_max_upload_mb_check CHECK ((max_upload_mb >= 1)),
    CONSTRAINT danmaku_file_settings_season_max_files_check CHECK ((season_max_files >= 1)),
    CONSTRAINT danmaku_file_settings_season_max_upload_mb_check CHECK ((season_max_upload_mb >= 1))
);

CREATE TABLE public.episodes (
    id bigint NOT NULL,
    season_id bigint NOT NULL,
    number integer NOT NULL,
    title text,
    duration integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    bangumi_episode_id bigint,
    CONSTRAINT episodes_bangumi_episode_id_check CHECK ((bangumi_episode_id > 0)),
    CONSTRAINT episodes_duration_check CHECK (((duration IS NULL) OR (duration >= 0))),
    CONSTRAINT episodes_number_check CHECK ((number >= 0))
);

ALTER TABLE public.episodes ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.episodes_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.file_set_files (
    id bigint NOT NULL,
    file_set_id bigint NOT NULL,
    name text NOT NULL,
    sha256 bytea NOT NULL,
    size integer NOT NULL,
    content bytea NOT NULL,
    uploaded_at timestamp with time zone,
    CONSTRAINT file_set_files_name_check CHECK ((name <> ''::text)),
    CONSTRAINT file_set_files_sha256_check CHECK ((octet_length(sha256) = 32)),
    CONSTRAINT file_set_files_size_check CHECK (((size >= 0) AND (size = octet_length(content))))
);

ALTER TABLE public.file_set_files ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.file_set_files_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.file_sets (
    id bigint NOT NULL
);

ALTER TABLE public.file_sets ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.file_sets_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.follow_settings (
    id smallint NOT NULL,
    scan_interval_ms bigint NOT NULL,
    check_interval_ms bigint NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT follow_settings_check_interval_ms_check CHECK ((check_interval_ms > 0)),
    CONSTRAINT follow_settings_id_check CHECK ((id = 1)),
    CONSTRAINT follow_settings_scan_interval_ms_check CHECK ((scan_interval_ms > 0))
);

CREATE SEQUENCE public.lease_tokens
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE public.leases (
    key text NOT NULL,
    token bigint NOT NULL,
    expires_at timestamp with time zone NOT NULL
);

CREATE TABLE public.scheduled_fetch_settings (
    id smallint NOT NULL,
    interval_ms bigint NOT NULL,
    window_ms bigint NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT scheduled_fetch_settings_id_check CHECK ((id = 1)),
    CONSTRAINT scheduled_fetch_settings_interval_ms_check CHECK ((interval_ms > 0)),
    CONSTRAINT scheduled_fetch_settings_window_ms_check CHECK ((window_ms >= 0))
);

CREATE TABLE public.season_binding_collection_items (
    season_binding_id bigint NOT NULL,
    ref jsonb NOT NULL,
    "position" integer NOT NULL,
    number integer,
    label text NOT NULL,
    last_error text,
    last_error_at timestamp with time zone,
    bangumi_episode_id bigint,
    CONSTRAINT season_binding_collection_items_bangumi_episode_id_check CHECK ((bangumi_episode_id > 0)),
    CONSTRAINT season_binding_collection_items_error_pair_check CHECK (((last_error IS NULL) = (last_error_at IS NULL))),
    CONSTRAINT season_binding_collection_items_position_check CHECK (("position" >= 1))
);

CREATE TABLE public.season_binding_collections (
    season_binding_id bigint NOT NULL,
    kind text DEFAULT 'collection'::text NOT NULL,
    adapter text NOT NULL,
    ref jsonb NOT NULL,
    link text,
    numbered_by_rule boolean NOT NULL,
    follow boolean DEFAULT true NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    last_error text,
    last_checked_at timestamp with time zone,
    finished boolean DEFAULT false NOT NULL,
    retry_after timestamp with time zone,
    CONSTRAINT season_binding_collections_adapter_check CHECK ((adapter <> ''::text)),
    CONSTRAINT season_binding_collections_kind_check CHECK ((kind = 'collection'::text)),
    CONSTRAINT season_binding_collections_link_check CHECK (((link IS NULL) OR (link <> ''::text))),
    CONSTRAINT season_binding_collections_status_check CHECK ((status = ANY (ARRAY['active'::text, 'dead'::text])))
);

CREATE TABLE public.season_binding_folder_entries (
    id bigint NOT NULL,
    season_binding_id bigint NOT NULL,
    kind text DEFAULT 'folder'::text NOT NULL,
    label text NOT NULL,
    "position" integer NOT NULL,
    file_set_id bigint NOT NULL,
    CONSTRAINT season_binding_folder_entries_kind_check CHECK ((kind = 'folder'::text)),
    CONSTRAINT season_binding_folder_entries_label_check CHECK ((label <> ''::text)),
    CONSTRAINT season_binding_folder_entries_position_check CHECK (("position" >= 1))
);

ALTER TABLE public.season_binding_folder_entries ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.season_binding_folder_entries_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.season_binding_overrides (
    season_binding_id bigint NOT NULL,
    entry_key text NOT NULL,
    action text NOT NULL,
    episode_number integer,
    CONSTRAINT season_binding_overrides_action_check CHECK ((((action = 'pin'::text) AND (episode_number IS NOT NULL) AND (episode_number >= 0)) OR ((action = 'ignore'::text) AND (episode_number IS NULL)))),
    CONSTRAINT season_binding_overrides_entry_key_check CHECK ((entry_key <> ''::text))
);

CREATE TABLE public.season_bindings (
    id bigint NOT NULL,
    season_id bigint NOT NULL,
    title text NOT NULL,
    mapping_from integer NOT NULL,
    mapping_to integer NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    episode_patterns text[] NOT NULL,
    kind text NOT NULL,
    default_offset_ms integer DEFAULT 0 NOT NULL,
    CONSTRAINT season_bindings_default_offset_ms_check CHECK (((default_offset_ms >= '-86400000'::integer) AND (default_offset_ms <= 86400000))),
    CONSTRAINT season_bindings_episode_patterns_check CHECK ((cardinality(episode_patterns) >= 1)),
    CONSTRAINT season_bindings_episode_patterns_elements_check CHECK (((array_ndims(episode_patterns) = 1) AND (array_position(episode_patterns, NULL::text) IS NULL))),
    CONSTRAINT season_bindings_kind_check CHECK ((kind = ANY (ARRAY['collection'::text, 'folder'::text]))),
    CONSTRAINT season_bindings_mapping_from_check CHECK ((mapping_from >= 0)),
    CONSTRAINT season_bindings_mapping_to_check CHECK ((mapping_to >= 0))
);

ALTER TABLE public.season_bindings ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.season_bindings_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.seasons (
    id bigint NOT NULL,
    series_id bigint NOT NULL,
    number integer NOT NULL,
    title text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    search_title text DEFAULT ''::text NOT NULL,
    bangumi_subject_id bigint,
    CONSTRAINT seasons_bangumi_subject_id_check CHECK ((bangumi_subject_id > 0)),
    CONSTRAINT seasons_number_check CHECK ((number >= 0))
);

ALTER TABLE public.seasons ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.seasons_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.series (
    id bigint NOT NULL,
    type text NOT NULL,
    title text NOT NULL,
    original_title text,
    year integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    tmdb_id bigint,
    catalog_source_id text,
    premiere_date date,
    poster_tag text DEFAULT ''::text NOT NULL,
    poster_content_type text,
    poster_data bytea,
    poster_sha256 bytea,
    search_title text DEFAULT ''::text NOT NULL,
    search_original_title text DEFAULT ''::text NOT NULL,
    CONSTRAINT series_poster_check CHECK ((((poster_data IS NULL) AND (poster_content_type IS NULL) AND (poster_sha256 IS NULL) AND (poster_tag = ''::text)) OR ((poster_data IS NOT NULL) AND (poster_content_type IS NOT NULL) AND (poster_content_type <> ''::text) AND (poster_sha256 IS NOT NULL) AND (octet_length(poster_sha256) = 32)))),
    CONSTRAINT series_title_check CHECK ((btrim(title) <> ''::text)),
    CONSTRAINT series_tmdb_id_check CHECK ((tmdb_id > 0)),
    CONSTRAINT series_type_check CHECK ((type = ANY (ARRAY['tv'::text, 'movie'::text])))
);

ALTER TABLE public.series ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.series_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.source_animeko_settings (
    id smallint NOT NULL,
    base_url text NOT NULL,
    rate_limit_ms bigint NOT NULL,
    proxy text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT source_animeko_settings_base_url_check CHECK ((base_url <> ''::text)),
    CONSTRAINT source_animeko_settings_id_check CHECK ((id = 1)),
    CONSTRAINT source_animeko_settings_rate_limit_ms_check CHECK ((rate_limit_ms > 0))
);

CREATE TABLE public.source_bahamut_settings (
    id smallint NOT NULL,
    requests_per_second double precision NOT NULL,
    burst integer NOT NULL,
    request_timeout_ms bigint NOT NULL,
    proxy text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT source_bahamut_settings_burst_check CHECK ((burst >= 1)),
    CONSTRAINT source_bahamut_settings_id_check CHECK ((id = 1)),
    CONSTRAINT source_bahamut_settings_request_timeout_ms_check CHECK ((request_timeout_ms > 0)),
    CONSTRAINT source_bahamut_settings_requests_per_second_check CHECK (((requests_per_second > (0)::double precision) AND (requests_per_second < 'Infinity'::double precision)))
);

CREATE TABLE public.source_bilibili_settings (
    id smallint NOT NULL,
    sessdata text DEFAULT ''::text NOT NULL,
    requests_per_second double precision NOT NULL,
    burst integer NOT NULL,
    fetch_concurrency integer NOT NULL,
    request_timeout_ms bigint NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT source_bilibili_settings_burst_check CHECK ((burst >= 1)),
    CONSTRAINT source_bilibili_settings_fetch_concurrency_check CHECK ((fetch_concurrency >= 1)),
    CONSTRAINT source_bilibili_settings_id_check CHECK ((id = 1)),
    CONSTRAINT source_bilibili_settings_request_timeout_ms_check CHECK ((request_timeout_ms > 0)),
    CONSTRAINT source_bilibili_settings_requests_per_second_check CHECK (((requests_per_second > (0)::double precision) AND (requests_per_second < 'Infinity'::double precision)))
);

CREATE TABLE public.source_dandanplay_settings (
    id smallint NOT NULL,
    app_id text DEFAULT ''::text NOT NULL,
    app_secret text DEFAULT ''::text NOT NULL,
    with_related boolean DEFAULT true NOT NULL,
    base_url text NOT NULL,
    rate_limit_ms bigint NOT NULL,
    proxy text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT source_dandanplay_settings_base_url_check CHECK ((base_url <> ''::text)),
    CONSTRAINT source_dandanplay_settings_id_check CHECK ((id = 1)),
    CONSTRAINT source_dandanplay_settings_rate_limit_ms_check CHECK ((rate_limit_ms > 0))
);

CREATE TABLE public.sync_runs (
    id bigint NOT NULL,
    trigger text NOT NULL,
    status text NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    finished_at timestamp with time zone,
    total integer,
    done integer DEFAULT 0 NOT NULL,
    created_series integer DEFAULT 0 NOT NULL,
    created_seasons integer DEFAULT 0 NOT NULL,
    created_episodes integer DEFAULT 0 NOT NULL,
    warnings jsonb DEFAULT '[]'::jsonb NOT NULL,
    warning_count integer DEFAULT 0 NOT NULL,
    error text,
    CONSTRAINT sync_runs_counts_check CHECK ((((total IS NULL) OR (total >= 0)) AND (done >= 0) AND (created_series >= 0) AND (created_seasons >= 0) AND (created_episodes >= 0) AND (warning_count >= 0))),
    CONSTRAINT sync_runs_state_check CHECK ((((status = 'running'::text) AND (finished_at IS NULL) AND (error IS NULL)) OR ((status = 'succeeded'::text) AND (finished_at IS NOT NULL) AND (error IS NULL)) OR ((status = 'failed'::text) AND (finished_at IS NOT NULL)) OR ((status = 'interrupted'::text) AND (error IS NULL)))),
    CONSTRAINT sync_runs_status_check CHECK ((status = ANY (ARRAY['running'::text, 'succeeded'::text, 'failed'::text, 'interrupted'::text]))),
    CONSTRAINT sync_runs_trigger_check CHECK ((trigger = ANY (ARRAY['manual'::text, 'schedule'::text]))),
    CONSTRAINT sync_runs_warnings_check CHECK (((jsonb_typeof(warnings) = 'array'::text) AND (warning_count >= jsonb_array_length(warnings))))
);

ALTER TABLE public.sync_runs ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.sync_runs_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.sync_settings (
    id smallint NOT NULL,
    interval_ms bigint NOT NULL,
    keep_runs integer NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT sync_settings_id_check CHECK ((id = 1)),
    CONSTRAINT sync_settings_interval_ms_check CHECK ((interval_ms >= 0)),
    CONSTRAINT sync_settings_keep_runs_check CHECK ((keep_runs >= 1))
);

ALTER TABLE ONLY public.binding_file_sources
    ADD CONSTRAINT binding_file_sources_pkey PRIMARY KEY (binding_id);

ALTER TABLE ONLY public.binding_remotes
    ADD CONSTRAINT binding_remotes_episode_id_adapter_ref_key UNIQUE (episode_id, adapter, ref);

ALTER TABLE ONLY public.binding_remotes
    ADD CONSTRAINT binding_remotes_pkey PRIMARY KEY (binding_id);

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_episode_id_id_kind_key UNIQUE (episode_id, id, kind);

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_id_kind_key UNIQUE (id, kind);

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.blocked_words
    ADD CONSTRAINT blocked_words_kind_dedup_key_key UNIQUE (kind, dedup_key);

ALTER TABLE ONLY public.blocked_words
    ADD CONSTRAINT blocked_words_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.catalog_source_jellyfin_settings
    ADD CONSTRAINT catalog_source_jellyfin_settings_pkey PRIMARY KEY (catalog_source_id);

ALTER TABLE ONLY public.catalog_source_settings
    ADD CONSTRAINT catalog_source_settings_id_kind_key UNIQUE (id, kind);

ALTER TABLE ONLY public.catalog_source_settings
    ADD CONSTRAINT catalog_source_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ch_convert_settings
    ADD CONSTRAINT ch_convert_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.dandanplay_settings
    ADD CONSTRAINT dandanplay_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.danmaku_file_settings
    ADD CONSTRAINT danmaku_file_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.danmaku
    ADD CONSTRAINT danmaku_pkey PRIMARY KEY (binding_id, platform, source_id);

ALTER TABLE ONLY public.episodes
    ADD CONSTRAINT episodes_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.episodes
    ADD CONSTRAINT episodes_season_id_number_key UNIQUE (season_id, number);

ALTER TABLE ONLY public.file_set_files
    ADD CONSTRAINT file_set_files_file_set_id_sha256_key UNIQUE (file_set_id, sha256);

ALTER TABLE ONLY public.file_set_files
    ADD CONSTRAINT file_set_files_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.file_sets
    ADD CONSTRAINT file_sets_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.follow_settings
    ADD CONSTRAINT follow_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.leases
    ADD CONSTRAINT leases_pkey PRIMARY KEY (key);

ALTER TABLE ONLY public.scheduled_fetch_settings
    ADD CONSTRAINT scheduled_fetch_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.season_binding_collection_items
    ADD CONSTRAINT season_binding_collection_items_pkey PRIMARY KEY (season_binding_id, ref);

ALTER TABLE ONLY public.season_binding_collection_items
    ADD CONSTRAINT season_binding_collection_items_position_key UNIQUE (season_binding_id, "position") DEFERRABLE;

ALTER TABLE ONLY public.season_binding_collections
    ADD CONSTRAINT season_binding_collections_pkey PRIMARY KEY (season_binding_id);

ALTER TABLE ONLY public.season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_file_set_id_key UNIQUE (file_set_id);

ALTER TABLE ONLY public.season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_position_key UNIQUE (season_binding_id, "position") DEFERRABLE;

ALTER TABLE ONLY public.season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_season_binding_id_label_key UNIQUE (season_binding_id, label);

ALTER TABLE ONLY public.season_binding_overrides
    ADD CONSTRAINT season_binding_overrides_pkey PRIMARY KEY (season_binding_id, entry_key);

ALTER TABLE ONLY public.season_bindings
    ADD CONSTRAINT season_bindings_id_kind_key UNIQUE (id, kind);

ALTER TABLE ONLY public.season_bindings
    ADD CONSTRAINT season_bindings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.seasons
    ADD CONSTRAINT seasons_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.seasons
    ADD CONSTRAINT seasons_series_id_number_key UNIQUE (series_id, number);

ALTER TABLE ONLY public.series
    ADD CONSTRAINT series_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.source_animeko_settings
    ADD CONSTRAINT source_animeko_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.source_bahamut_settings
    ADD CONSTRAINT source_bahamut_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.source_bilibili_settings
    ADD CONSTRAINT source_bilibili_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.source_dandanplay_settings
    ADD CONSTRAINT source_dandanplay_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.sync_runs
    ADD CONSTRAINT sync_runs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.sync_settings
    ADD CONSTRAINT sync_settings_pkey PRIMARY KEY (id);

CREATE INDEX binding_file_sources_file_set_id_idx ON public.binding_file_sources USING btree (file_set_id);

CREATE INDEX bindings_remote_created_at_idx ON public.bindings USING btree (created_at) WHERE (kind = 'remote'::text);

CREATE UNIQUE INDEX bindings_season_binding_id_episode_id_idx ON public.bindings USING btree (season_binding_id, episode_id) WHERE (season_binding_id IS NOT NULL);

CREATE INDEX danmaku_binding_id_time_ms_idx ON public.danmaku USING btree (binding_id, time_ms);

CREATE INDEX episodes_season_id_created_at_idx ON public.episodes USING btree (season_id, created_at);

CREATE INDEX season_binding_collection_items_error_idx ON public.season_binding_collection_items USING btree (season_binding_id) WHERE (last_error IS NOT NULL);

CREATE INDEX season_binding_collections_follow_idx ON public.season_binding_collections USING btree (last_checked_at NULLS FIRST, season_binding_id) WHERE follow;

CREATE UNIQUE INDEX season_binding_overrides_pin_episode_idx ON public.season_binding_overrides USING btree (season_binding_id, episode_number) WHERE (action = 'pin'::text);

CREATE INDEX season_bindings_season_id_idx ON public.season_bindings USING btree (season_id);

CREATE INDEX seasons_search_title_compact_trgm_idx ON public.seasons USING gin (replace(search_title, ' '::text, ''::text) public.gin_trgm_ops) WHERE (search_title <> ''::text);

CREATE UNIQUE INDEX series_natural_key_idx ON public.series USING btree (type, title, year) NULLS NOT DISTINCT WHERE (tmdb_id IS NULL);

CREATE INDEX series_search_original_title_compact_trgm_idx ON public.series USING gin (replace(search_original_title, ' '::text, ''::text) public.gin_trgm_ops) WHERE (search_original_title <> ''::text);

CREATE INDEX series_search_title_compact_trgm_idx ON public.series USING gin (replace(search_title, ' '::text, ''::text) public.gin_trgm_ops);

CREATE UNIQUE INDEX series_tmdb_id_type_idx ON public.series USING btree (tmdb_id, type) WHERE (tmdb_id IS NOT NULL);

CREATE UNIQUE INDEX sync_runs_single_running_idx ON public.sync_runs USING btree ((true)) WHERE (status = 'running'::text);

ALTER TABLE ONLY public.binding_file_sources
    ADD CONSTRAINT binding_file_sources_binding_id_kind_fkey FOREIGN KEY (binding_id, kind) REFERENCES public.bindings(id, kind) ON DELETE CASCADE;

ALTER TABLE ONLY public.binding_file_sources
    ADD CONSTRAINT binding_file_sources_file_set_id_fkey FOREIGN KEY (file_set_id) REFERENCES public.file_sets(id) ON DELETE RESTRICT;

ALTER TABLE ONLY public.binding_remotes
    ADD CONSTRAINT binding_remotes_episode_id_binding_id_kind_fkey FOREIGN KEY (episode_id, binding_id, kind) REFERENCES public.bindings(episode_id, id, kind) ON DELETE CASCADE;

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_episode_id_fkey FOREIGN KEY (episode_id) REFERENCES public.episodes(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_season_binding_id_fkey FOREIGN KEY (season_binding_id) REFERENCES public.season_bindings(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.catalog_source_jellyfin_settings
    ADD CONSTRAINT catalog_source_jellyfin_settings_catalog_source_id_kind_fkey FOREIGN KEY (catalog_source_id, kind) REFERENCES public.catalog_source_settings(id, kind) ON DELETE CASCADE;

ALTER TABLE ONLY public.danmaku
    ADD CONSTRAINT danmaku_binding_id_fkey FOREIGN KEY (binding_id) REFERENCES public.bindings(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.episodes
    ADD CONSTRAINT episodes_season_id_fkey FOREIGN KEY (season_id) REFERENCES public.seasons(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.file_set_files
    ADD CONSTRAINT file_set_files_file_set_id_fkey FOREIGN KEY (file_set_id) REFERENCES public.file_sets(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.season_binding_collection_items
    ADD CONSTRAINT season_binding_collection_items_season_binding_id_fkey FOREIGN KEY (season_binding_id) REFERENCES public.season_binding_collections(season_binding_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.season_binding_collections
    ADD CONSTRAINT season_binding_collections_season_binding_id_kind_fkey FOREIGN KEY (season_binding_id, kind) REFERENCES public.season_bindings(id, kind) ON DELETE CASCADE;

ALTER TABLE ONLY public.season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_file_set_id_fkey FOREIGN KEY (file_set_id) REFERENCES public.file_sets(id) ON DELETE RESTRICT;

ALTER TABLE ONLY public.season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_season_binding_id_kind_fkey FOREIGN KEY (season_binding_id, kind) REFERENCES public.season_bindings(id, kind) ON DELETE CASCADE;

ALTER TABLE ONLY public.season_binding_overrides
    ADD CONSTRAINT season_binding_overrides_season_binding_id_fkey FOREIGN KEY (season_binding_id) REFERENCES public.season_bindings(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.season_bindings
    ADD CONSTRAINT season_bindings_season_id_fkey FOREIGN KEY (season_id) REFERENCES public.seasons(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.seasons
    ADD CONSTRAINT seasons_series_id_fkey FOREIGN KEY (series_id) REFERENCES public.series(id) ON DELETE CASCADE;
