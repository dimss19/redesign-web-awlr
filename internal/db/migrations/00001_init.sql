-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'timescaledb') THEN
    CREATE EXTENSION IF NOT EXISTS timescaledb;
  END IF;
END $$;
-- +goose StatementEnd

CREATE TABLE users (
  id            BIGSERIAL PRIMARY KEY,
  username      TEXT NOT NULL UNIQUE,
  name          TEXT NOT NULL,
  password_hash TEXT NOT NULL,
  role          TEXT NOT NULL CHECK (role IN ('admin', 'operator')),
  is_active     BOOLEAN NOT NULL DEFAULT TRUE,
  failed_logins INT NOT NULL DEFAULT 0,
  locked_until  TIMESTAMPTZ,
  last_login    TIMESTAMPTZ,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
  token_hash  TEXT PRIMARY KEY,
  user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  csrf_token  TEXT NOT NULL,
  expires_at  TIMESTAMPTZ NOT NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_idx ON sessions(user_id);

-- Stasiun. kind: 'awlr' = monitoring saja, 'gate' = AWLR dengan pintu otomatis.
CREATE TABLE stations (
  id             BIGSERIAL PRIMARY KEY,
  code           TEXT NOT NULL UNIQUE,
  name           TEXT NOT NULL,
  kind           TEXT NOT NULL CHECK (kind IN ('awlr', 'gate')),
  location       TEXT NOT NULL DEFAULT '',
  latitude       DOUBLE PRECISION NOT NULL,
  longitude      DOUBLE PRECISION NOT NULL,
  -- Kalibrasi: elevasi = sensor_height - jarak_terukur + level_offset
  sensor_height  DOUBLE PRECISION NOT NULL DEFAULT 0,
  level_offset   DOUBLE PRECISION NOT NULL DEFAULT 0,
  -- Batas siaga (meter). NULL / enabled=false berarti tidak dipakai.
  alert_enabled  BOOLEAN NOT NULL DEFAULT FALSE,
  waspada_level  DOUBLE PRECISION,
  waspada_on     BOOLEAN NOT NULL DEFAULT FALSE,
  siaga_level    DOUBLE PRECISION,
  siaga_on       BOOLEAN NOT NULL DEFAULT FALSE,
  awas_level     DOUBLE PRECISION,
  awas_on        BOOLEAN NOT NULL DEFAULT FALSE,
  -- Setpoint mode AUTO (khusus stasiun pintu), dikirim ke PLC.
  auto_sp_high   DOUBLE PRECISION,
  auto_sp_low    DOUBLE PRECISION,
  gate_min       DOUBLE PRECISION NOT NULL DEFAULT 0,
  gate_max       DOUBLE PRECISION NOT NULL DEFAULT 100,
  is_active      BOOLEAN NOT NULL DEFAULT TRUE,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Snapshot terakhir per stasiun (satu baris per stasiun).
CREATE TABLE station_live (
  station_id     BIGINT PRIMARY KEY REFERENCES stations(id) ON DELETE CASCADE,
  last_seen      TIMESTAMPTZ,
  device_online  BOOLEAN NOT NULL DEFAULT FALSE,
  distance       DOUBLE PRECISION,
  elevation      DOUBLE PRECISION,
  battery        DOUBLE PRECISION,
  signal         DOUBLE PRECISION,
  -- Khusus stasiun pintu
  gate_position  DOUBLE PRECISION,
  gate_mode      TEXT,
  gate_status    TEXT,
  motor          TEXT,
  limit_open     BOOLEAN,
  limit_close    BOOLEAN,
  interlock_ok   BOOLEAN,
  interlock_code INT,
  state_at       TIMESTAMPTZ,
  applied_settings JSONB,
  applied_at     TIMESTAMPTZ
);

CREATE TABLE telemetry (
  station_id    BIGINT NOT NULL REFERENCES stations(id) ON DELETE CASCADE,
  ts            TIMESTAMPTZ NOT NULL,
  distance      DOUBLE PRECISION,
  elevation     DOUBLE PRECISION,
  battery       DOUBLE PRECISION,
  signal        DOUBLE PRECISION,
  gate_position DOUBLE PRECISION,
  PRIMARY KEY (station_id, ts)
);

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'timescaledb') THEN
    PERFORM create_hypertable('telemetry', 'ts', chunk_time_interval => INTERVAL '7 days');
  END IF;
END $$;
-- +goose StatementEnd

CREATE TABLE calibrations (
  id               BIGSERIAL PRIMARY KEY,
  station_id       BIGINT NOT NULL REFERENCES stations(id) ON DELETE CASCADE,
  user_id          BIGINT REFERENCES users(id) ON DELETE SET NULL,
  old_sensor_height DOUBLE PRECISION NOT NULL,
  new_sensor_height DOUBLE PRECISION NOT NULL,
  old_offset       DOUBLE PRECISION NOT NULL,
  new_offset       DOUBLE PRECISION NOT NULL,
  reference_level  DOUBLE PRECISION,
  note             TEXT NOT NULL DEFAULT '',
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX calibrations_station_idx ON calibrations(station_id, created_at DESC);

CREATE TABLE commands (
  id           UUID PRIMARY KEY,
  station_id   BIGINT NOT NULL REFERENCES stations(id) ON DELETE CASCADE,
  user_id      BIGINT REFERENCES users(id) ON DELETE SET NULL,
  command      TEXT NOT NULL,
  value        TEXT,
  seq          INT NOT NULL,
  status       TEXT NOT NULL,
  result_code  INT,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX commands_station_idx ON commands(station_id, created_at DESC);

-- Alarm: level (siaga elevasi), offline (tidak ada data), device (dari PLC).
CREATE TABLE alarms (
  id           BIGSERIAL PRIMARY KEY,
  station_id   BIGINT NOT NULL REFERENCES stations(id) ON DELETE CASCADE,
  kind         TEXT NOT NULL,
  code         TEXT NOT NULL,
  severity     TEXT NOT NULL,
  message      TEXT NOT NULL,
  value        DOUBLE PRECISION,
  triggered_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  cleared_at   TIMESTAMPTZ
);
CREATE INDEX alarms_active_idx ON alarms(station_id) WHERE cleared_at IS NULL;
CREATE INDEX alarms_time_idx ON alarms(triggered_at DESC);

CREATE TABLE audit_log (
  id         BIGSERIAL PRIMARY KEY,
  user_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
  action     TEXT NOT NULL,
  entity     TEXT NOT NULL DEFAULT '',
  entity_id  TEXT NOT NULL DEFAULT '',
  detail     JSONB,
  ip         TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX audit_time_idx ON audit_log(created_at DESC);

CREATE TABLE config (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

-- +goose Down
DROP TABLE config, audit_log, alarms, commands, calibrations, telemetry, station_live, stations, sessions, users;
