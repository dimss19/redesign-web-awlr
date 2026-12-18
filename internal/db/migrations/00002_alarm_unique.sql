-- +goose Up
-- Bersihkan alarm aktif ganda, sisakan yang paling awal.
UPDATE alarms a SET cleared_at = now()
WHERE a.cleared_at IS NULL AND EXISTS (
  SELECT 1 FROM alarms b
  WHERE b.cleared_at IS NULL AND b.station_id = a.station_id AND b.kind = a.kind
    AND (a.kind <> 'device' OR b.code = a.code) AND b.id < a.id
);
-- Maksimal satu alarm aktif per stasiun untuk siaga elevasi & offline, dan per kode untuk alarm perangkat.
CREATE UNIQUE INDEX alarms_one_active_kind ON alarms(station_id, kind) WHERE cleared_at IS NULL AND kind IN ('level', 'offline');
CREATE UNIQUE INDEX alarms_one_active_code ON alarms(station_id, code) WHERE cleared_at IS NULL AND kind = 'device';

-- +goose Down
DROP INDEX alarms_one_active_kind;
DROP INDEX alarms_one_active_code;
