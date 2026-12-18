package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---- Perintah pintu ----

func (st *Store) NextCommandSeq(ctx context.Context, stationID int64) (int, error) {
	var seq int
	err := st.DB.QueryRow(ctx, `SELECT COALESCE(max(seq),0) FROM commands WHERE station_id=$1`, stationID).Scan(&seq)
	seq = seq%65535 + 1
	return seq, err
}

func (st *Store) CreateCommand(ctx context.Context, c *Command, userID int64) error {
	_, err := st.DB.Exec(ctx, `INSERT INTO commands (id, station_id, user_id, command, value, seq, status)
	  VALUES ($1,$2,$3,$4,$5,$6,$7)`, c.ID, c.StationID, userID, c.Command, c.Value, c.Seq, c.Status)
	return err
}

// UpdateCommandStatus memperbarui status; status final (DONE/REJECTED/FAILED/TIMEOUT) tidak ditimpa.
func (st *Store) UpdateCommandStatus(ctx context.Context, id string, status string, code *int) (*Command, error) {
	row := st.DB.QueryRow(ctx, `UPDATE commands SET status=$2, result_code=COALESCE($3, result_code), updated_at=now()
	  WHERE id=$1 AND status NOT IN ('DONE','REJECTED','FAILED','TIMEOUT','STOPPED')
	  RETURNING id, station_id, command, value, seq, status, result_code, created_at, updated_at`, id, status, code)
	var c Command
	err := row.Scan(&c.ID, &c.StationID, &c.Command, &c.Value, &c.Seq, &c.Status, &c.ResultCode, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &c, err
}

// SupersedeCommands menandai perintah gerak yang masih berjalan sebagai dihentikan
// (dipanggil saat PLC menerima STOP atau pergantian mode).
func (st *Store) SupersedeCommands(ctx context.Context, stationID int64, exceptID string) ([]Command, error) {
	rows, err := st.DB.Query(ctx, `UPDATE commands SET status='STOPPED', updated_at=now()
	  WHERE station_id=$1 AND id<>$2 AND status IN ('SENT','ACCEPTED') AND command IN ('OPEN','CLOSE','SET_POSITION')
	  RETURNING id, station_id, command, value, seq, status, result_code, created_at, updated_at`, stationID, exceptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Command
	for rows.Next() {
		var c Command
		if err := rows.Scan(&c.ID, &c.StationID, &c.Command, &c.Value, &c.Seq, &c.Status, &c.ResultCode, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CommandIDBySeq mencari perintah berdasarkan seq (untuk perangkat yang tidak mengirim balik cmd_id).
func (st *Store) CommandIDBySeq(ctx context.Context, stationID int64, seq int) (string, error) {
	var id string
	err := st.DB.QueryRow(ctx, `SELECT id FROM commands WHERE station_id=$1 AND seq=$2 ORDER BY created_at DESC LIMIT 1`,
		stationID, seq).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

// TimeoutCommands menandai perintah SENT yang belum dibalas dalam batas waktu.
func (st *Store) TimeoutCommands(ctx context.Context, older time.Duration) ([]Command, error) {
	rows, err := st.DB.Query(ctx, `UPDATE commands SET status='TIMEOUT', updated_at=now()
	  WHERE status='SENT' AND created_at < now() - $1::interval
	  RETURNING id, station_id, command, value, seq, status, result_code, created_at, updated_at`, older)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Command
	for rows.Next() {
		var c Command
		if err := rows.Scan(&c.ID, &c.StationID, &c.Command, &c.Value, &c.Seq, &c.Status, &c.ResultCode, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (st *Store) ListCommands(ctx context.Context, stationID int64, limit int) ([]Command, error) {
	rows, err := st.DB.Query(ctx, `SELECT c.id, c.station_id, COALESCE(u.name,'-'), c.command, c.value, c.seq, c.status,
	  c.result_code, c.created_at, c.updated_at FROM commands c LEFT JOIN users u ON u.id=c.user_id
	  WHERE c.station_id=$1 ORDER BY c.created_at DESC LIMIT $2`, stationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Command
	for rows.Next() {
		var c Command
		if err := rows.Scan(&c.ID, &c.StationID, &c.UserName, &c.Command, &c.Value, &c.Seq, &c.Status,
			&c.ResultCode, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- Alarm ----

func (st *Store) ActiveAlarm(ctx context.Context, stationID int64, kind, code string) (*Alarm, error) {
	q := `SELECT id, station_id, kind, code, severity, message, value, triggered_at FROM alarms
	  WHERE station_id=$1 AND kind=$2 AND cleared_at IS NULL`
	args := []any{stationID, kind}
	if code != "" {
		q += ` AND code=$3`
		args = append(args, code)
	}
	q += ` ORDER BY triggered_at DESC LIMIT 1`
	var a Alarm
	err := st.DB.QueryRow(ctx, q, args...).Scan(&a.ID, &a.StationID, &a.Kind, &a.Code, &a.Severity, &a.Message, &a.Value, &a.TriggeredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &a, err
}

func (st *Store) OpenAlarm(ctx context.Context, a *Alarm) error {
	return st.DB.QueryRow(ctx, `INSERT INTO alarms (station_id, kind, code, severity, message, value)
	  VALUES ($1,$2,$3,$4,$5,$6) RETURNING id, triggered_at`, a.StationID, a.Kind, a.Code, a.Severity, a.Message, a.Value).
		Scan(&a.ID, &a.TriggeredAt)
}

func (st *Store) ClearAlarm(ctx context.Context, id int64) error {
	_, err := st.DB.Exec(ctx, `UPDATE alarms SET cleared_at=now() WHERE id=$1 AND cleared_at IS NULL`, id)
	return err
}

func (st *Store) ClearStationAlarms(ctx context.Context, stationID int64, kind string) error {
	_, err := st.DB.Exec(ctx, `UPDATE alarms SET cleared_at=now() WHERE station_id=$1 AND kind=$2 AND cleared_at IS NULL`, stationID, kind)
	return err
}

type AlarmFilter struct {
	StationID  int64
	StationIDs []int64 // bila tidak nil: hanya stasiun ini (akses Operator)
	Active     *bool
	Limit      int
	Offset     int
}

func (st *Store) ListAlarms(ctx context.Context, f AlarmFilter) ([]Alarm, int, error) {
	where := ` WHERE s.is_active`
	args := []any{}
	if f.StationID > 0 {
		args = append(args, f.StationID)
		where += ` AND a.station_id=$1`
	}
	if f.StationIDs != nil {
		args = append(args, f.StationIDs)
		where += ` AND a.station_id = ANY($` + itoa(len(args)) + `)`
	}
	if f.Active != nil {
		if *f.Active {
			where += ` AND a.cleared_at IS NULL`
		} else {
			where += ` AND a.cleared_at IS NOT NULL`
		}
	}
	var total int
	if err := st.DB.QueryRow(ctx, `SELECT count(*) FROM alarms a JOIN stations s ON s.id=a.station_id`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT a.id, a.station_id, s.code, s.name, a.kind, a.code, a.severity, a.message, a.value, a.triggered_at, a.cleared_at
	  FROM alarms a JOIN stations s ON s.id=a.station_id` + where + ` ORDER BY a.triggered_at DESC`
	if f.Limit > 0 {
		q += ` LIMIT ` + itoa(f.Limit) + ` OFFSET ` + itoa(f.Offset)
	}
	rows, err := st.DB.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Alarm
	for rows.Next() {
		var a Alarm
		if err := rows.Scan(&a.ID, &a.StationID, &a.StationCode, &a.StationName, &a.Kind, &a.Code, &a.Severity,
			&a.Message, &a.Value, &a.TriggeredAt, &a.ClearedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

func (st *Store) CountActiveAlarms(ctx context.Context) (int, error) {
	return st.CountActiveAlarmsIn(ctx, nil)
}

// CountActiveAlarmsIn menghitung alarm aktif; ids nil berarti semua stasiun.
func (st *Store) CountActiveAlarmsIn(ctx context.Context, ids []int64) (int, error) {
	var n int
	q := `SELECT count(*) FROM alarms a JOIN stations s ON s.id=a.station_id WHERE a.cleared_at IS NULL AND s.is_active`
	args := []any{}
	if ids != nil {
		q += ` AND a.station_id = ANY($1)`
		args = append(args, ids)
	}
	err := st.DB.QueryRow(ctx, q, args...).Scan(&n)
	return n, err
}

// ---- Audit ----

func (st *Store) Audit(ctx context.Context, userID int64, action, entity, entityID string, detail any, ip string) {
	var raw []byte
	if detail != nil {
		raw, _ = json.Marshal(detail)
	}
	var uid any
	if userID > 0 {
		uid = userID
	}
	_, _ = st.DB.Exec(ctx, `INSERT INTO audit_log (user_id, action, entity, entity_id, detail, ip) VALUES ($1,$2,$3,$4,$5,$6)`,
		uid, action, entity, entityID, raw, ip)
}

func (st *Store) ListAudit(ctx context.Context, limit, offset int) ([]AuditEntry, int, error) {
	var total int
	if err := st.DB.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := st.DB.Query(ctx, `SELECT a.id, COALESCE(u.name,'Sistem'), a.action, a.entity, a.entity_id, a.detail, a.ip, a.created_at
	  FROM audit_log a LEFT JOIN users u ON u.id=a.user_id ORDER BY a.created_at DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.UserName, &e.Action, &e.Entity, &e.EntityID, &e.Detail, &e.IP, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// ---- Konfigurasi ----

func (st *Store) GetConfig(ctx context.Context) (map[string]string, error) {
	rows, err := st.DB.Query(ctx, `SELECT key, value FROM config`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func (st *Store) SetConfig(ctx context.Context, kv map[string]string) error {
	tx, err := st.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for k, v := range kv {
		if _, err := tx.Exec(ctx, `INSERT INTO config (key, value) VALUES ($1,$2) ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func itoa(n int) string {
	if n < 0 {
		n = 0
	}
	b := []byte{}
	if n == 0 {
		return "0"
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
