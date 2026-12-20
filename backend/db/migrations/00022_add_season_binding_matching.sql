-- +goose Up
-- 季绑定三层匹配：合集条目缓存对称保存 Bangumi Episode ID；条目覆盖独立子表守住动作配对与手动指定集号唯一性。
ALTER TABLE season_binding_collection_items
    ADD COLUMN bangumi_episode_id bigint,
    ADD CONSTRAINT season_binding_collection_items_bangumi_episode_id_check
        CHECK (bangumi_episode_id > 0);

CREATE TABLE season_binding_overrides (
    season_binding_id bigint  NOT NULL
        REFERENCES season_bindings (id) ON DELETE CASCADE,
    entry_key         text    NOT NULL,
    action            text    NOT NULL,
    episode_number    integer,
    PRIMARY KEY (season_binding_id, entry_key),
    CONSTRAINT season_binding_overrides_entry_key_check CHECK (entry_key <> ''),
    CONSTRAINT season_binding_overrides_action_check CHECK (
        (action = 'pin'    AND episode_number IS NOT NULL AND episode_number >= 0) OR
        (action = 'ignore' AND episode_number IS NULL)
    )
);

CREATE UNIQUE INDEX season_binding_overrides_pin_episode_idx
    ON season_binding_overrides (season_binding_id, episode_number)
    WHERE action = 'pin';

-- +goose Down
DROP TABLE season_binding_overrides;

ALTER TABLE season_binding_collection_items
    DROP COLUMN bangumi_episode_id;
