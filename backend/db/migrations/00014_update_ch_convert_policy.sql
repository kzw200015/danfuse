-- +goose Up
-- +goose StatementBegin
ALTER TABLE ch_convert_settings
    ADD COLUMN mode text NOT NULL DEFAULT 'follow'
        CHECK (mode IN ('follow', 'none', 'simplified', 'traditional'));

UPDATE ch_convert_settings
SET mode = CASE default_mode
    WHEN 1 THEN 'simplified'
    WHEN 2 THEN 'traditional'
    ELSE 'follow'
END;

ALTER TABLE ch_convert_settings
    DROP COLUMN default_mode;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE ch_convert_settings
    ADD COLUMN default_mode smallint NOT NULL DEFAULT 0
        CHECK (default_mode IN (0, 1, 2));

UPDATE ch_convert_settings
SET default_mode = CASE mode
    WHEN 'simplified' THEN 1
    WHEN 'traditional' THEN 2
    ELSE 0
END;

ALTER TABLE ch_convert_settings
    DROP COLUMN mode;
-- +goose StatementEnd
