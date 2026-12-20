-- +goose Up
-- 季与集的 Bangumi ID（Subject ID / Episode ID）：由目录源单向同步写入，不参与剧的身份，不建唯一约束。
ALTER TABLE seasons
    ADD COLUMN bangumi_subject_id bigint,
    ADD CONSTRAINT seasons_bangumi_subject_id_check CHECK (bangumi_subject_id > 0);

ALTER TABLE episodes
    ADD COLUMN bangumi_episode_id bigint,
    ADD CONSTRAINT episodes_bangumi_episode_id_check CHECK (bangumi_episode_id > 0);

-- +goose Down
ALTER TABLE episodes
    DROP COLUMN bangumi_episode_id;

ALTER TABLE seasons
    DROP COLUMN bangumi_subject_id;
