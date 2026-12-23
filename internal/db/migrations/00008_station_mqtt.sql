-- +goose Up
-- Akun MQTT alat per stasiun. Password disimpan terbaca agar administrator bisa melihatnya lagi
-- saat memasang alat; broker sendiri hanya menyimpan hash-nya.
ALTER TABLE stations ADD COLUMN mqtt_user TEXT UNIQUE, ADD COLUMN mqtt_password TEXT;

-- +goose Down
ALTER TABLE stations DROP COLUMN mqtt_user, DROP COLUMN mqtt_password;
