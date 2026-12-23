package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const stationCols = `s.id, s.code, s.name, s.kind, s.location, s.latitude, s.longitude,
 s.sensor_height, s.level_offset, s.alert_enabled, s.waspada_level, s.waspada_on,
 s.siaga_level, s.siaga_on, s.awas_level, s.awas_on, s.auto_sp_high, s.auto_sp_low,
 s.gate_min, s.gate_max, s.is_active, s.created_at, s.updated_at, s.dry_calib,
 l.last_seen, COALESCE(l.device_online, false), l.distance, l.elevation, l.battery, l.signal,
 l.gate_position, l.gate_mode, l.gate_status, l.motor, l.limit_open, l.limit_close,
 l.interlock_ok, l.interlock_code, l.state_at, l.applied_settings, l.applied_at`

const stationFrom = ` FROM stations s LEFT JOIN station_live l ON l.station_id = s.id `

func scanStation(row pgx.Row) (*Station, error) {
	var s Station
	l := &s.Live
	err := row.Scan(&s.ID, &s.Code, &s.Name, &s.Kind, &s.Location, &s.Latitude, &s.Longitude,
		&s.SensorHeight, &s.LevelOffset, &s.AlertEnabled, &s.WaspadaLevel, &s.WaspadaOn,
		&s.SiagaLevel, &s.SiagaOn, &s.AwasLevel, &s.AwasOn, &s.AutoSPHigh, &s.AutoSPLow,
		&s.GateMin, &s.GateMax, &s.IsActive, &s.CreatedAt, &s.UpdatedAt, &s.DryCalib,
		&l.LastSeen, &l.DeviceOnline, &l.Distance, &l.Elevation, &l.Battery, &l.Signal,
		&l.GatePosition, &l.GateMode, &l.GateStatus, &l.Motor, &l.LimitOpen, &l.LimitClose,
		&l.InterlockOK, &l.InterlockCode, &l.StateAt, &l.AppliedSettings, &l.AppliedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err == nil {
		clampPtr0(l.Distance) // elevasi boleh minus
	}
	return &s, err
}

// ListStations mengembalikan stasiun; activeOnly=true untuk tampilan operasional.
func (st *Store) ListStations(ctx context.Context, activeOnly bool) ([]*Station, error) {
	q := `SELECT ` + stationCols + stationFrom
	if activeOnly {
		q += ` WHERE s.is_active`
	}
	q += ` ORDER BY s.name, s.code`
	rows, err := st.DB.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Station
	for rows.Next() {
		s, err := scanStation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (st *Store) StationByCode(ctx context.Context, code string) (*Station, error) {
	return scanStation(st.DB.QueryRow(ctx, `SELECT `+stationCols+stationFrom+` WHERE s.code = $1`, code))
}

func (st *Store) StationByID(ctx context.Context, id int64) (*Station, error) {
	return scanStation(st.DB.QueryRow(ctx, `SELECT `+stationCols+stationFrom+` WHERE s.id = $1`, id))
}

func (st *Store) CodeExists(ctx context.Context, code string, exceptID int64) (bool, error) {
	var n int
	err := st.DB.QueryRow(ctx, `SELECT count(*) FROM stations WHERE lower(code) = lower($1) AND id <> $2`, code, exceptID).Scan(&n)
	return n > 0, err
}

func (st *Store) CreateStation(ctx context.Context, s *Station) error {
	tx, err := st.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `INSERT INTO stations (code, name, kind, location, latitude, longitude,
	  sensor_height, level_offset, alert_enabled, waspada_level, waspada_on, siaga_level, siaga_on,
	  awas_level, awas_on, auto_sp_high, auto_sp_low, gate_min, gate_max, is_active)
	  VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20) RETURNING id`,
		s.Code, s.Name, s.Kind, s.Location, s.Latitude, s.Longitude, s.SensorHeight, s.LevelOffset,
		s.AlertEnabled, s.WaspadaLevel, s.WaspadaOn, s.SiagaLevel, s.SiagaOn, s.AwasLevel, s.AwasOn,
		s.AutoSPHigh, s.AutoSPLow, s.GateMin, s.GateMax, s.IsActive).Scan(&s.ID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO station_live (station_id) VALUES ($1)`, s.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateStation menyimpan data stasiun (tanpa kalibrasi; kalibrasi lewat UpdateCalibration).
func (st *Store) UpdateStation(ctx context.Context, s *Station) error {
	_, err := st.DB.Exec(ctx, `UPDATE stations SET code=$2, name=$3, kind=$4, location=$5, latitude=$6,
	  longitude=$7, alert_enabled=$8, waspada_level=$9, waspada_on=$10, siaga_level=$11, siaga_on=$12,
	  awas_level=$13, awas_on=$14, auto_sp_high=$15, auto_sp_low=$16, gate_min=$17, gate_max=$18,
	  is_active=$19, updated_at=now() WHERE id=$1`,
		s.ID, s.Code, s.Name, s.Kind, s.Location, s.Latitude, s.Longitude, s.AlertEnabled,
		s.WaspadaLevel, s.WaspadaOn, s.SiagaLevel, s.SiagaOn, s.AwasLevel, s.AwasOn,
		s.AutoSPHigh, s.AutoSPLow, s.GateMin, s.GateMax, s.IsActive)
	return err
}

func (st *Store) DeleteStation(ctx context.Context, id int64) error {
	_, err := st.DB.Exec(ctx, `DELETE FROM stations WHERE id=$1`, id)
	return err
}

// UpdateCalibration mengubah tinggi sensor dan koreksi, mencatat riwayat,
// dan (opsional) menghitung ulang elevasi pada data riwayat.
func (st *Store) UpdateCalibration(ctx context.Context, s *Station, userID int64, newHeight, newOffset float64, ref *float64, note string, recompute bool) error {
	tx, err := st.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO calibrations (station_id, user_id, old_sensor_height, new_sensor_height,
	  old_offset, new_offset, reference_level, note) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		s.ID, userID, s.SensorHeight, newHeight, s.LevelOffset, newOffset, ref, note); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE stations SET sensor_height=$2, level_offset=$3, updated_at=now() WHERE id=$1`,
		s.ID, newHeight, newOffset); err != nil {
		return err
	}
	// Elevasi snapshot selalu diperbarui agar tampilan langsung konsisten.
	if _, err := tx.Exec(ctx, `UPDATE station_live SET elevation = $2 - distance + $3 WHERE station_id=$1 AND distance IS NOT NULL`,
		s.ID, newHeight, newOffset); err != nil {
		return err
	}
	if recompute {
		if _, err := tx.Exec(ctx, `UPDATE telemetry SET elevation = $2 - distance + $3 WHERE station_id=$1 AND distance IS NOT NULL`,
			s.ID, newHeight, newOffset); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (st *Store) ListCalibrations(ctx context.Context, stationID int64, limit int) ([]Calibration, error) {
	rows, err := st.DB.Query(ctx, `SELECT c.id, COALESCE(u.name, CASE WHEN c.note LIKE 'Otomatis:%' THEN 'Sistem' ELSE '(user dihapus)' END), c.old_sensor_height, c.new_sensor_height,
	  c.old_offset, c.new_offset, c.reference_level, c.note, c.created_at
	  FROM calibrations c LEFT JOIN users u ON u.id = c.user_id
	  WHERE c.station_id=$1 ORDER BY c.created_at DESC LIMIT $2`, stationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Calibration
	for rows.Next() {
		var c Calibration
		if err := rows.Scan(&c.ID, &c.UserName, &c.OldSensorHeight, &c.NewSensorHeight, &c.OldOffset,
			&c.NewOffset, &c.ReferenceLevel, &c.Note, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- Data masuk dari perangkat ----

// InsertTelemetry menyimpan satu data dan memperbarui snapshot bila lebih baru.
// latest=true bila data ini menjadi data terbaru stasiun (bukan data susulan/riwayat).
func (st *Store) InsertTelemetry(ctx context.Context, stationID int64, p Point) (latest bool, err error) {
	clampPoint(&p) // pembacaan minus tidak pernah tersimpan
	tx, err := st.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO telemetry (station_id, ts, distance, elevation, battery, signal, gate_position)
	  VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (station_id, ts) DO NOTHING`,
		stationID, p.TS, p.Distance, p.Elevation, p.Battery, p.Signal, p.GatePosition); err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO station_live (station_id, last_seen, device_online, distance, elevation, battery, signal, gate_position)
	  VALUES ($1,$2,true,$3,$4,$5,$6,$7)
	  ON CONFLICT (station_id) DO UPDATE SET last_seen=EXCLUDED.last_seen, device_online=true,
	    distance=EXCLUDED.distance, elevation=EXCLUDED.elevation,
	    battery=COALESCE(EXCLUDED.battery, station_live.battery),
	    signal=COALESCE(EXCLUDED.signal, station_live.signal),
	    gate_position=COALESCE(EXCLUDED.gate_position, station_live.gate_position)
	  WHERE station_live.last_seen IS NULL OR station_live.last_seen <= EXCLUDED.last_seen`,
		stationID, p.TS, p.Distance, p.Elevation, p.Battery, p.Signal, p.GatePosition)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, tx.Commit(ctx)
}

func (st *Store) SetDeviceOnline(ctx context.Context, stationID int64, online bool) error {
	_, err := st.DB.Exec(ctx, `INSERT INTO station_live (station_id, device_online) VALUES ($1,$2)
	  ON CONFLICT (station_id) DO UPDATE SET device_online=EXCLUDED.device_online`, stationID, online)
	return err
}

type GateState struct {
	Mode          string   `json:"mode"`
	Gate          string   `json:"gate"`
	Motor         string   `json:"motor"`
	LimitOpen     *bool    `json:"lim_open"`
	LimitClose    *bool    `json:"lim_close"`
	InterlockOK   *bool    `json:"ilk_ok"`
	InterlockCode *int     `json:"ilk_code"`
	Position      *float64 `json:"gp"`
}

func (st *Store) UpdateGateState(ctx context.Context, stationID int64, g GateState, at time.Time) error {
	_, err := st.DB.Exec(ctx, `INSERT INTO station_live (station_id, gate_mode, gate_status, motor, limit_open, limit_close, interlock_ok, interlock_code, gate_position, state_at)
	  VALUES ($1, NULLIF($2,''), NULLIF($3,''), NULLIF($4,''), $5, $6, $7, $8, $9, $10)
	  ON CONFLICT (station_id) DO UPDATE SET
	    gate_mode=COALESCE(EXCLUDED.gate_mode, station_live.gate_mode),
	    gate_status=COALESCE(EXCLUDED.gate_status, station_live.gate_status),
	    motor=COALESCE(EXCLUDED.motor, station_live.motor),
	    limit_open=COALESCE(EXCLUDED.limit_open, station_live.limit_open),
	    limit_close=COALESCE(EXCLUDED.limit_close, station_live.limit_close),
	    interlock_ok=COALESCE(EXCLUDED.interlock_ok, station_live.interlock_ok),
	    interlock_code=COALESCE(EXCLUDED.interlock_code, station_live.interlock_code),
	    gate_position=COALESCE(EXCLUDED.gate_position, station_live.gate_position),
	    state_at=EXCLUDED.state_at`,
		stationID, g.Mode, g.Gate, g.Motor, g.LimitOpen, g.LimitClose, g.InterlockOK, g.InterlockCode, g.Position, at)
	return err
}

func (st *Store) UpdateAppliedSettings(ctx context.Context, stationID int64, raw []byte) error {
	_, err := st.DB.Exec(ctx, `INSERT INTO station_live (station_id, applied_settings, applied_at) VALUES ($1,$2,now())
	  ON CONFLICT (station_id) DO UPDATE SET applied_settings=EXCLUDED.applied_settings, applied_at=now()`, stationID, raw)
	return err
}

// ---- Riwayat ----

// Series mengembalikan deret waktu untuk grafik. bucket=0 berarti data mentah.
func (st *Store) Series(ctx context.Context, stationID int64, from, to time.Time, bucket time.Duration) ([]Point, error) {
	var rows pgx.Rows
	var err error
	if bucket <= 0 {
		rows, err = st.DB.Query(ctx, `SELECT ts, distance, elevation, battery, signal, gate_position FROM telemetry
		  WHERE station_id=$1 AND ts >= $2 AND ts <= $3 ORDER BY ts`, stationID, from, to)
	} else {
		rows, err = st.DB.Query(ctx, `SELECT date_bin($4::interval, ts, $2) AS b, -- awal periode = tengah malam zona pengguna
		  avg(distance), avg(elevation), avg(battery), avg(signal), avg(gate_position) FROM telemetry
		  WHERE station_id=$1 AND ts >= $2 AND ts <= $3 GROUP BY b ORDER BY b`, stationID, from, to, bucket)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.TS, &p.Distance, &p.Elevation, &p.Battery, &p.Signal, &p.GatePosition); err != nil {
			return nil, err
		}
		clampPoint(&p)
		out = append(out, p)
	}
	return out, rows.Err()
}

// HistoryPage mengembalikan data mentah terbaru-dulu untuk tabel riwayat.
func (st *Store) HistoryPage(ctx context.Context, stationID int64, from, to time.Time, limit, offset int) ([]Point, int, error) {
	var total int
	if err := st.DB.QueryRow(ctx, `SELECT count(*) FROM telemetry WHERE station_id=$1 AND ts >= $2 AND ts <= $3`,
		stationID, from, to).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT ts, distance, elevation, battery, signal, gate_position FROM telemetry
	  WHERE station_id=$1 AND ts >= $2 AND ts <= $3 ORDER BY ts DESC`
	args := []any{stationID, from, to}
	if limit > 0 {
		q += ` LIMIT $4 OFFSET $5`
		args = append(args, limit, offset)
	}
	rows, err := st.DB.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.TS, &p.Distance, &p.Elevation, &p.Battery, &p.Signal, &p.GatePosition); err != nil {
			return nil, 0, err
		}
		clampPoint(&p)
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// SparkAll mengembalikan rata-rata elevasi per bucket untuk banyak stasiun sekaligus
// (grafik mini di peta). Kunci: station_id.
func (st *Store) SparkAll(ctx context.Context, ids []int64, from time.Time, bucket time.Duration) (map[int64][]Point, error) {
	rows, err := st.DB.Query(ctx, `SELECT station_id, date_bin($3::interval, ts, TIMESTAMPTZ '2000-01-01') AS b, avg(elevation)
	  FROM telemetry WHERE station_id = ANY($1) AND ts >= $2 GROUP BY station_id, b ORDER BY station_id, b`, ids, from, bucket)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]Point{}
	for rows.Next() {
		var id int64
		var p Point
		if err := rows.Scan(&id, &p.TS, &p.Elevation); err != nil {
			return nil, err
		}
		clampPoint(&p)
		out[id] = append(out[id], p)
	}
	return out, rows.Err()
}

// StationMQTT: akun MQTT alat milik stasiun (kosong bila belum ada).
func (st *Store) StationMQTT(ctx context.Context, id int64) (user, password string, err error) {
	err = st.DB.QueryRow(ctx, `SELECT COALESCE(mqtt_user,''), COALESCE(mqtt_password,'') FROM stations WHERE id = $1`, id).Scan(&user, &password)
	return
}

func (st *Store) SetStationMQTT(ctx context.Context, id int64, user, password string) error {
	_, err := st.DB.Exec(ctx, `UPDATE stations SET mqtt_user = NULLIF($2,''), mqtt_password = NULLIF($3,'') WHERE id = $1`, id, user, password)
	return err
}

// MQTTUserTaken: user sudah dipakai stasiun lain.
func (st *Store) MQTTUserTaken(ctx context.Context, user string, exceptID int64) (bool, error) {
	var n int
	err := st.DB.QueryRow(ctx, `SELECT count(*) FROM stations WHERE mqtt_user = $1 AND id <> $2`, user, exceptID).Scan(&n)
	return n > 0, err
}

func (st *Store) MarkDryCalib(ctx context.Context, id int64) error {
	_, err := st.DB.Exec(ctx, `UPDATE stations SET dry_calib = true WHERE id = $1`, id)
	return err
}

// ApplyDryCalib: jarak pertama dari sensor dijadikan tinggi sensor ke dasar (koreksi 0), jadi elevasi = 0.
// Hanya berlaku sekali; tercatat di riwayat kalibrasi tanpa nama pengguna.
func (st *Store) ApplyDryCalib(ctx context.Context, s *Station, dist float64) (bool, error) {
	tx, err := st.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE stations SET sensor_height=$2, level_offset=0, dry_calib=false, updated_at=now() WHERE id=$1 AND dry_calib`, s.ID, dist)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO calibrations (station_id, user_id, old_sensor_height, new_sensor_height,
	  old_offset, new_offset, reference_level, note) VALUES ($1,NULL,$2,$3,$4,0,0,'Otomatis: sungai kering, data jarak pertama')`,
		s.ID, s.SensorHeight, dist, s.LevelOffset); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
