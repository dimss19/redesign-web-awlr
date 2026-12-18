-- +goose Up
-- Zona waktu tampilan per pengguna (diatur administrator): WIB, WITA, atau WIT.
ALTER TABLE users ADD COLUMN timezone TEXT NOT NULL DEFAULT 'WIB' CHECK (timezone IN ('WIB','WITA','WIT'));

-- +goose Down
ALTER TABLE users DROP COLUMN timezone;
