-- +goose Up
-- Format laporan unduhan. owner_id 0 = format bawaan (diatur administrator),
-- owner_id > 0 = format milik operator tertentu (menimpa format bawaan).
CREATE TABLE report_settings (
  owner_id   BIGINT PRIMARY KEY,
  data       JSONB NOT NULL DEFAULT '{}',
  logo       BYTEA,
  logo_type  TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE report_settings;
