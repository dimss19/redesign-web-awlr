-- +goose Up
-- Logo dan nama instansi per operator: tampil di header dan laporan saat operator itu masuk.
CREATE TABLE user_brand (
  user_id    BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  org_name   TEXT NOT NULL DEFAULT '',
  logo       BYTEA,
  logo_type  TEXT NOT NULL DEFAULT '',
  logo_mode  TEXT NOT NULL DEFAULT 'mono',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE user_brand;
