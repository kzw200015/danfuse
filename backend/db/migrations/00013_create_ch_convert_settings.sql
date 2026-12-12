-- +goose Up
-- +goose StatementBegin
CREATE TABLE ch_convert_settings (
    id smallint PRIMARY KEY CHECK (id = 1),
    default_mode smallint NOT NULL DEFAULT 0 CHECK (default_mode IN (0, 1, 2)),
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO ch_convert_settings (id, default_mode) VALUES (1, 0);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE ch_convert_settings;
-- +goose StatementEnd
