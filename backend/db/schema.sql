-- 由 go run ./cmd/dev schema 根据 db/migrations 生成，不要手改。表结构以迁移为准，这里只用来查看。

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
    CONSTRAINT binding_remotes_consecutive_empty_fetches_check CHECK ((consecutive_empty_fetches >= 0)),
    CONSTRAINT binding_remotes_duration_check CHECK (((duration IS NULL) OR (duration >= 0))),
    CONSTRAINT binding_remotes_kind_check CHECK ((kind = 'remote'::text)),
    CONSTRAINT binding_remotes_status_check CHECK ((status = ANY (ARRAY['active'::text, 'dead'::text])))
);

CREATE TABLE public.bindings (
    id bigint NOT NULL,
    episode_id bigint NOT NULL,
    "offset" double precision DEFAULT 0 NOT NULL,
    content_version integer DEFAULT 0 NOT NULL,
    danmaku_count integer DEFAULT 0 NOT NULL,
    title text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    season_binding_id bigint,
    kind text NOT NULL,
    max_time_ms integer DEFAULT 0 NOT NULL,
    CONSTRAINT bindings_kind_check CHECK ((kind = ANY (ARRAY['remote'::text, 'file'::text])))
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
    CONSTRAINT blocked_words_kind_check CHECK ((kind = ANY (ARRAY['keyword'::text, 'regex'::text])))
);

ALTER TABLE public.blocked_words ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.blocked_words_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ch_convert_settings (
    id smallint NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    mode text DEFAULT 'follow'::text NOT NULL,
    CONSTRAINT ch_convert_settings_id_check CHECK ((id = 1)),
    CONSTRAINT ch_convert_settings_mode_check CHECK ((mode = ANY (ARRAY['follow'::text, 'none'::text, 'simplified'::text, 'traditional'::text])))
);

CREATE TABLE public.danmaku (
    binding_id bigint NOT NULL,
    source_id text NOT NULL,
    time_ms integer NOT NULL,
    mode smallint NOT NULL,
    color integer NOT NULL,
    text text NOT NULL,
    platform text DEFAULT ''::text NOT NULL,
    CONSTRAINT danmaku_color_check CHECK (((color >= 0) AND (color <= 16777215)))
);

CREATE TABLE public.episodes (
    id bigint NOT NULL,
    season_id bigint NOT NULL,
    number integer NOT NULL,
    title text,
    duration integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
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
    uploaded_at timestamp with time zone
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
    id bigint NOT NULL,
    file_count integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT file_sets_file_count_check CHECK ((file_count >= 0))
);

ALTER TABLE public.file_sets ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.file_sets_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.images (
    id bigint NOT NULL,
    content_type text NOT NULL,
    data bytea NOT NULL,
    sha256 bytea NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.images ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.images_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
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

CREATE TABLE public.season_binding_collection_items (
    season_binding_id bigint NOT NULL,
    ref jsonb NOT NULL,
    "position" integer NOT NULL,
    number integer,
    label text NOT NULL,
    last_error text,
    last_error_at timestamp with time zone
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
    CONSTRAINT season_binding_collections_kind_check CHECK ((kind = 'collection'::text)),
    CONSTRAINT season_binding_collections_status_check CHECK ((status = ANY (ARRAY['active'::text, 'dead'::text])))
);

CREATE TABLE public.season_binding_folder_entries (
    id bigint NOT NULL,
    season_binding_id bigint NOT NULL,
    kind text DEFAULT 'folder'::text NOT NULL,
    label text NOT NULL,
    "position" integer NOT NULL,
    file_set_id bigint NOT NULL,
    CONSTRAINT season_binding_folder_entries_kind_check CHECK ((kind = 'folder'::text))
);

ALTER TABLE public.season_binding_folder_entries ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.season_binding_folder_entries_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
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
    default_offset double precision DEFAULT 0 NOT NULL,
    CONSTRAINT season_bindings_default_offset_check CHECK (((default_offset >= ('-86400'::integer)::double precision) AND (default_offset <= (86400)::double precision))),
    CONSTRAINT season_bindings_episode_patterns_check CHECK ((cardinality(episode_patterns) >= 1)),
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
    search_vector tsvector DEFAULT ''::tsvector NOT NULL,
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
    poster_image_id bigint,
    tmdb_id bigint,
    catalog_source_id text,
    premiere_date date,
    poster_tag text DEFAULT ''::text NOT NULL,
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
    CONSTRAINT sync_runs_status_check CHECK ((status = ANY (ARRAY['running'::text, 'succeeded'::text, 'failed'::text, 'interrupted'::text]))),
    CONSTRAINT sync_runs_trigger_check CHECK ((trigger = ANY (ARRAY['manual'::text, 'schedule'::text])))
);

ALTER TABLE public.sync_runs ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.sync_runs_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

ALTER TABLE ONLY public.binding_file_sources
    ADD CONSTRAINT binding_file_sources_pkey PRIMARY KEY (binding_id);

ALTER TABLE ONLY public.binding_remotes
    ADD CONSTRAINT binding_remotes_episode_id_adapter_ref_key UNIQUE (episode_id, adapter, ref);

ALTER TABLE ONLY public.binding_remotes
    ADD CONSTRAINT binding_remotes_pkey PRIMARY KEY (binding_id);

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_id_episode_id_kind_key UNIQUE (id, episode_id, kind);

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_id_kind_key UNIQUE (id, kind);

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_season_binding_id_episode_id_key UNIQUE (season_binding_id, episode_id);

ALTER TABLE ONLY public.blocked_words
    ADD CONSTRAINT blocked_words_kind_dedup_key_key UNIQUE (kind, dedup_key);

ALTER TABLE ONLY public.blocked_words
    ADD CONSTRAINT blocked_words_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ch_convert_settings
    ADD CONSTRAINT ch_convert_settings_pkey PRIMARY KEY (id);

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

ALTER TABLE ONLY public.images
    ADD CONSTRAINT images_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.leases
    ADD CONSTRAINT leases_pkey PRIMARY KEY (key);

ALTER TABLE ONLY public.season_binding_collection_items
    ADD CONSTRAINT season_binding_collection_items_pkey PRIMARY KEY (season_binding_id, ref);

ALTER TABLE ONLY public.season_binding_collections
    ADD CONSTRAINT season_binding_collections_pkey PRIMARY KEY (season_binding_id);

ALTER TABLE ONLY public.season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_file_set_id_key UNIQUE (file_set_id);

ALTER TABLE ONLY public.season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.season_binding_folder_entries
    ADD CONSTRAINT season_binding_folder_entries_season_binding_id_label_key UNIQUE (season_binding_id, label);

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

ALTER TABLE ONLY public.series
    ADD CONSTRAINT series_poster_image_id_key UNIQUE (poster_image_id);

ALTER TABLE ONLY public.series
    ADD CONSTRAINT series_type_tmdb_id_key UNIQUE (type, tmdb_id);

ALTER TABLE ONLY public.sync_runs
    ADD CONSTRAINT sync_runs_pkey PRIMARY KEY (id);

CREATE INDEX binding_file_sources_file_set_id_idx ON public.binding_file_sources USING btree (file_set_id);

CREATE INDEX bindings_episode_id_idx ON public.bindings USING btree (episode_id);

CREATE INDEX bindings_remote_created_at_idx ON public.bindings USING btree (created_at) WHERE (kind = 'remote'::text);

CREATE INDEX danmaku_binding_id_time_ms_idx ON public.danmaku USING btree (binding_id, time_ms);

CREATE INDEX season_bindings_season_id_idx ON public.season_bindings USING btree (season_id);

CREATE INDEX seasons_search_vector_idx ON public.seasons USING gin (search_vector);

CREATE UNIQUE INDEX series_natural_key_idx ON public.series USING btree (type, title, year) NULLS NOT DISTINCT WHERE (tmdb_id IS NULL);

ALTER TABLE ONLY public.binding_file_sources
    ADD CONSTRAINT binding_file_sources_binding_id_kind_fkey FOREIGN KEY (binding_id, kind) REFERENCES public.bindings(id, kind) ON DELETE CASCADE;

ALTER TABLE ONLY public.binding_file_sources
    ADD CONSTRAINT binding_file_sources_file_set_id_fkey FOREIGN KEY (file_set_id) REFERENCES public.file_sets(id) ON DELETE RESTRICT;

ALTER TABLE ONLY public.binding_remotes
    ADD CONSTRAINT binding_remotes_binding_id_episode_id_kind_fkey FOREIGN KEY (binding_id, episode_id, kind) REFERENCES public.bindings(id, episode_id, kind) ON DELETE CASCADE;

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_episode_id_fkey FOREIGN KEY (episode_id) REFERENCES public.episodes(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.bindings
    ADD CONSTRAINT bindings_season_binding_id_fkey FOREIGN KEY (season_binding_id) REFERENCES public.season_bindings(id) ON DELETE CASCADE;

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

ALTER TABLE ONLY public.season_bindings
    ADD CONSTRAINT season_bindings_season_id_fkey FOREIGN KEY (season_id) REFERENCES public.seasons(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.seasons
    ADD CONSTRAINT seasons_series_id_fkey FOREIGN KEY (series_id) REFERENCES public.series(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.series
    ADD CONSTRAINT series_poster_image_id_fkey FOREIGN KEY (poster_image_id) REFERENCES public.images(id);
