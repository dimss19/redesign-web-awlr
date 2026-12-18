-- +goose Up
-- Pindahkan format unduhan lama (config export_*) ke format laporan bawaan, lalu hapus kunci lama.
INSERT INTO report_settings (owner_id, data)
SELECT 0, jsonb_strip_nulls(jsonb_build_object(
  'title',   (SELECT value FROM config WHERE key = 'export_title'),
  'decimal', (SELECT value FROM config WHERE key = 'export_decimal'),
  'sep',     (SELECT value FROM config WHERE key = 'export_csv_sep'),
  'time',    (SELECT value FROM config WHERE key = 'export_time_format'),
  'columns', CASE WHEN EXISTS (SELECT 1 FROM config WHERE key = 'export_columns') THEN
               (SELECT COALESCE(jsonb_object_agg(trim(c), true), '{}'::jsonb)
                  FROM config, unnest(string_to_array(value, ',')) AS c
                 WHERE key = 'export_columns' AND trim(c) <> '') END))
WHERE EXISTS (SELECT 1 FROM config WHERE key LIKE 'export\_%')
ON CONFLICT (owner_id) DO NOTHING;
DELETE FROM config WHERE key LIKE 'export\_%';

-- +goose Down
SELECT 1;
