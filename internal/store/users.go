package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const userCols = `id, username, name, role, is_active, password_hash, failed_logins, locked_until, last_login, created_at, timezone`

func scanUser(row pgx.Row) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.Name, &u.Role, &u.IsActive, &u.PasswordHash,
		&u.FailedLogins, &u.LockedUntil, &u.LastLogin, &u.CreatedAt, &u.Timezone)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &u, err
}

func (st *Store) UserByUsername(ctx context.Context, username string) (*User, error) {
	return scanUser(st.DB.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE lower(username)=lower($1)`, username))
}

func (st *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(st.DB.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id=$1`, id))
}

func (st *Store) ListUsers(ctx context.Context) ([]*User, error) {
	rows, err := st.DB.Query(ctx, `SELECT `+userCols+` FROM users ORDER BY role, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (st *Store) CountActiveAdmins(ctx context.Context) (int, error) {
	var n int
	err := st.DB.QueryRow(ctx, `SELECT count(*) FROM users WHERE role='admin' AND is_active`).Scan(&n)
	return n, err
}

func (st *Store) CreateUser(ctx context.Context, u *User) error {
	if u.Timezone == "" {
		u.Timezone = "WIB" // samakan dengan DEFAULT kolom; admin awal & demo tidak mengisinya
	}
	return st.DB.QueryRow(ctx, `INSERT INTO users (username, name, password_hash, role, is_active, timezone)
	  VALUES ($1,$2,$3,$4,$5,$6) RETURNING id, created_at`, u.Username, u.Name, u.PasswordHash, u.Role, u.IsActive, u.Timezone).
		Scan(&u.ID, &u.CreatedAt)
}

func (st *Store) UpdateUser(ctx context.Context, u *User) error {
	_, err := st.DB.Exec(ctx, `UPDATE users SET username=$6, name=$2, role=$3, is_active=$4, timezone=$5 WHERE id=$1`, u.ID, u.Name, u.Role, u.IsActive, u.Timezone, u.Username)
	return err
}

func (st *Store) SetPassword(ctx context.Context, id int64, hash string) error {
	_, err := st.DB.Exec(ctx, `UPDATE users SET password_hash=$2, failed_logins=0, locked_until=NULL WHERE id=$1`, id, hash)
	return err
}

func (st *Store) LoginSucceeded(ctx context.Context, id int64) error {
	_, err := st.DB.Exec(ctx, `UPDATE users SET failed_logins=0, locked_until=NULL, last_login=now() WHERE id=$1`, id)
	return err
}

// LoginFailed menambah hitungan gagal; setelah 5 kali akun dikunci 15 menit.
func (st *Store) LoginFailed(ctx context.Context, id int64) error {
	_, err := st.DB.Exec(ctx, `UPDATE users SET
	  locked_until = CASE WHEN failed_logins + 1 >= 5 THEN now() + interval '15 minutes' ELSE locked_until END,
	  failed_logins = CASE WHEN failed_logins + 1 >= 5 THEN 0 ELSE failed_logins + 1 END WHERE id=$1`, id)
	return err
}

// ---- Sesi ----

func (st *Store) CreateSession(ctx context.Context, tokenHash string, userID int64, csrf string, expires time.Time) error {
	_, err := st.DB.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, csrf_token, expires_at) VALUES ($1,$2,$3,$4)`,
		tokenHash, userID, csrf, expires)
	return err
}

// SessionUser mengembalikan user aktif pemilik sesi beserta token CSRF.
func (st *Store) SessionUser(ctx context.Context, tokenHash string) (*User, string, error) {
	var csrf string
	var u User
	err := st.DB.QueryRow(ctx, `SELECT s.csrf_token, u.id, u.username, u.name, u.role, u.is_active, u.password_hash,
	  u.failed_logins, u.locked_until, u.last_login, u.created_at, u.timezone
	  FROM sessions s JOIN users u ON u.id = s.user_id
	  WHERE s.token_hash=$1 AND s.expires_at > now() AND u.is_active`, tokenHash).
		Scan(&csrf, &u.ID, &u.Username, &u.Name, &u.Role, &u.IsActive, &u.PasswordHash,
			&u.FailedLogins, &u.LockedUntil, &u.LastLogin, &u.CreatedAt, &u.Timezone)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	return &u, csrf, err
}

func (st *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := st.DB.Exec(ctx, `DELETE FROM sessions WHERE token_hash=$1`, tokenHash)
	return err
}

// DeleteUser menghapus akun. Sesi, akses stasiun, dan identitasnya ikut terhapus;
// riwayat perintah, kalibrasi, dan log aktivitas tetap ada tanpa nama pemilik.
func (st *Store) DeleteUser(ctx context.Context, id int64) error {
	_, err := st.DB.Exec(ctx, `DELETE FROM users WHERE id=$1`, id)
	return err
}

// DeleteUserSessions mengeluarkan user dari semua perangkat, kecuali sesi keepHash.
func (st *Store) DeleteUserSessions(ctx context.Context, userID int64, keepHash string) error {
	_, err := st.DB.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND token_hash <> $2`, userID, keepHash)
	return err
}

func (st *Store) PurgeExpiredSessions(ctx context.Context) error {
	_, err := st.DB.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`)
	return err
}

// UserStationIDs mengembalikan stasiun yang ditugaskan ke seorang pengguna.
func (st *Store) UserStationIDs(ctx context.Context, userID int64) (map[int64]bool, error) {
	rows, err := st.DB.Query(ctx, `SELECT station_id FROM user_stations WHERE user_id=$1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// SetUserStations mengganti daftar stasiun yang ditugaskan ke pengguna.
func (st *Store) SetUserStations(ctx context.Context, userID int64, ids []int64) error {
	tx, err := st.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM user_stations WHERE user_id=$1`, userID); err != nil {
		return err
	}
	if len(ids) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO user_stations (user_id, station_id)
		  SELECT $1, id FROM stations WHERE id = ANY($2) ON CONFLICT DO NOTHING`, userID, ids); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// UserStationCounts mengembalikan jumlah stasiun yang ditugaskan per pengguna.
func (st *Store) UserStationCounts(ctx context.Context) (map[int64]int, error) {
	rows, err := st.DB.Query(ctx, `SELECT user_id, count(*) FROM user_stations GROUP BY user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// UserBrand adalah logo dan nama instansi milik satu operator.
type UserBrand struct {
	OrgName   string
	Logo      []byte
	LogoType  string
	LogoMode  string
	UpdatedAt time.Time
}

func (st *Store) GetUserBrand(ctx context.Context, userID int64) (*UserBrand, error) {
	b := &UserBrand{}
	err := st.DB.QueryRow(ctx, `SELECT org_name, logo, logo_type, logo_mode, updated_at FROM user_brand WHERE user_id=$1`, userID).
		Scan(&b.OrgName, &b.Logo, &b.LogoType, &b.LogoMode, &b.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

// SetUserBrand menyimpan nama instansi dan mode logo. logo nil berarti logo tidak diubah;
// clearLogo menghapus logo (kembali ke logo bawaan).
func (st *Store) SetUserBrand(ctx context.Context, userID int64, org, mode string, logo []byte, logoType string, clearLogo bool) error {
	_, err := st.DB.Exec(ctx, `INSERT INTO user_brand (user_id, org_name, logo_mode, logo, logo_type, updated_at)
	  VALUES ($1,$2,$3,$4,$5,now())
	  ON CONFLICT (user_id) DO UPDATE SET org_name=EXCLUDED.org_name, logo_mode=EXCLUDED.logo_mode, updated_at=now(),
	    logo = CASE WHEN $6 THEN NULL WHEN EXCLUDED.logo IS NOT NULL THEN EXCLUDED.logo ELSE user_brand.logo END,
	    logo_type = CASE WHEN $6 THEN '' WHEN EXCLUDED.logo IS NOT NULL THEN EXCLUDED.logo_type ELSE user_brand.logo_type END`,
		userID, org, mode, logo, logoType, clearLogo)
	return err
}

// ReportRow adalah format laporan tersimpan (data JSON + logo laporan opsional).
type ReportRow struct {
	Data      []byte
	Logo      []byte
	LogoType  string
	UpdatedAt time.Time
}

// GetReport mengembalikan ErrNotFound bila pemilik belum punya format sendiri.
func (st *Store) GetReport(ctx context.Context, ownerID int64) (*ReportRow, error) {
	r := &ReportRow{}
	err := st.DB.QueryRow(ctx, `SELECT data, logo, logo_type, updated_at FROM report_settings WHERE owner_id=$1`, ownerID).
		Scan(&r.Data, &r.Logo, &r.LogoType, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// SetReport menyimpan format laporan. logo nil berarti logo tidak diubah; clearLogo menghapusnya.
func (st *Store) SetReport(ctx context.Context, ownerID int64, data, logo []byte, logoType string, clearLogo bool) error {
	_, err := st.DB.Exec(ctx, `INSERT INTO report_settings (owner_id, data, logo, logo_type, updated_at)
	  VALUES ($1,$2,$3,$4,now())
	  ON CONFLICT (owner_id) DO UPDATE SET data=EXCLUDED.data, updated_at=now(),
	    logo = CASE WHEN $5 THEN NULL WHEN EXCLUDED.logo IS NOT NULL THEN EXCLUDED.logo ELSE report_settings.logo END,
	    logo_type = CASE WHEN $5 THEN '' WHEN EXCLUDED.logo IS NOT NULL THEN EXCLUDED.logo_type ELSE report_settings.logo_type END`,
		ownerID, data, logo, logoType, clearLogo)
	return err
}

func (st *Store) DeleteReport(ctx context.Context, ownerID int64) error {
	_, err := st.DB.Exec(ctx, `DELETE FROM report_settings WHERE owner_id=$1`, ownerID)
	return err
}
