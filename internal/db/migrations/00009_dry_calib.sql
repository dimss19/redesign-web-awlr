-- +goose Up
-- Stasiun baru dipasang saat sungai kering: data jarak pertama dijadikan tinggi sensor (elevasi 0).
ALTER TABLE stations ADD COLUMN dry_calib BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE stations DROP COLUMN dry_calib;
