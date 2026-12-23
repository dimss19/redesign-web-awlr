// Package store berisi model data dan seluruh query database.
package store

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("data tidak ditemukan")

type Store struct {
	DB *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Store { return &Store{DB: db} }

const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"

	KindAWLR = "awlr"
	KindGate = "gate"
)

type User struct {
	ID           int64
	Username     string
	Name         string
	Role         string
	IsActive     bool
	PasswordHash string
	FailedLogins int
	LockedUntil  *time.Time
	LastLogin    *time.Time
	CreatedAt    time.Time
	Timezone     string // WIB | WITA | WIT

	// Stasiun yang boleh diakses Operator (diisi saat sesi dimuat). Administrator selalu bisa semua.
	StationIDs map[int64]bool
}

func (u *User) IsAdmin() bool { return u != nil && u.Role == RoleAdmin }

// CanAccess menentukan apakah pengguna boleh melihat dan mengendalikan stasiun ini.
func (u *User) CanAccess(stationID int64) bool {
	return u != nil && (u.IsAdmin() || u.StationIDs[stationID])
}

// AccessIDs mengembalikan daftar stasiun yang boleh diakses; nil berarti semua (Administrator).
func (u *User) AccessIDs() []int64 {
	if u.IsAdmin() {
		return nil
	}
	ids := make([]int64, 0, len(u.StationIDs))
	for id := range u.StationIDs {
		ids = append(ids, id)
	}
	return ids
}

func (u *User) RoleLabel() string { return RoleLabel(u.Role) }

func RoleLabel(r string) string {
	if r == RoleAdmin {
		return "Administrator"
	}
	return "Operator"
}

type Station struct {
	ID           int64
	Code         string
	Name         string
	Kind         string
	Location     string
	Latitude     float64
	Longitude    float64
	SensorHeight float64
	LevelOffset  float64
	AlertEnabled bool
	WaspadaLevel *float64
	WaspadaOn    bool
	SiagaLevel   *float64
	SiagaOn      bool
	AwasLevel    *float64
	AwasOn       bool
	AutoSPHigh   *float64
	AutoSPLow    *float64
	GateMin      float64
	GateMax      float64
	IsActive     bool
	DryCalib     bool // menunggu data pertama untuk kalibrasi sungai kering
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Live         Live
}

func (s *Station) IsGate() bool { return s.Kind == KindGate }

func (s *Station) KindLabel() string { return KindLabel(s.Kind) }

func KindLabel(k string) string {
	if k == KindGate {
		return "AWLR Pintu Otomatis"
	}
	return "AWLR Monitoring"
}

// clamp0: pembacaan tidak boleh negatif; nilai minus dari perangkat dianggap 0.
func clamp0(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}

func clampPtr0(p *float64) {
	if p != nil && *p < 0 {
		*p = 0
	}
}

func clampPoint(p *Point) {
	clampPtr0(p.Distance) // jarak minus = gangguan sensor; elevasi boleh minus
}

// Elevation menghitung elevasi muka air dari jarak sensor ke muka air.
func (s *Station) Elevation(distance float64) float64 {
	return s.SensorHeight - clamp0(distance) + s.LevelOffset // boleh minus: air di bawah titik nol
}

// AlertThreshold adalah satu tingkat batas siaga yang aktif.
type AlertThreshold struct {
	Level string // waspada | siaga | awas
	Label string
	Value float64
}

// Thresholds mengembalikan batas siaga yang aktif, urut dari terendah.
func (s *Station) Thresholds() []AlertThreshold {
	if !s.AlertEnabled {
		return nil
	}
	var out []AlertThreshold
	add := func(on bool, v *float64, level, label string) {
		if on && v != nil {
			out = append(out, AlertThreshold{level, label, *v})
		}
	}
	add(s.WaspadaOn, s.WaspadaLevel, "waspada", "Waspada")
	add(s.SiagaOn, s.SiagaLevel, "siaga", "Siaga")
	add(s.AwasOn, s.AwasLevel, "awas", "Awas")
	return out
}

// AlertLevel mengembalikan tingkat siaga tertinggi yang terlampaui ("" = normal).
func (s *Station) AlertLevel(elevation float64) string {
	level := ""
	best := -1e18
	for _, t := range s.Thresholds() {
		if elevation >= t.Value && t.Value > best {
			best = t.Value
			level = t.Level
		}
	}
	return level
}

func AlertLabel(level string) string {
	switch level {
	case "waspada":
		return "Waspada"
	case "siaga":
		return "Siaga"
	case "awas":
		return "Awas"
	}
	return "Normal"
}

type Live struct {
	LastSeen        *time.Time
	DeviceOnline    bool
	Distance        *float64
	Elevation       *float64
	Battery         *float64
	Signal          *float64
	GatePosition    *float64
	GateMode        *string
	GateStatus      *string
	Motor           *string
	LimitOpen       *bool
	LimitClose      *bool
	InterlockOK     *bool
	InterlockCode   *int
	StateAt         *time.Time
	AppliedSettings json.RawMessage
	AppliedAt       *time.Time
}

// IsOnline adalah SATU-SATUNYA definisi status online di seluruh aplikasi:
// perangkat tidak melaporkan offline (LWT) dan data terakhir masih dalam batas waktu.
func (l Live) IsOnline(now time.Time, staleSeconds int) bool {
	if l.LastSeen == nil || !l.DeviceOnline {
		return false
	}
	return now.Sub(*l.LastSeen) <= time.Duration(staleSeconds)*time.Second
}

type Point struct {
	TS           time.Time
	Distance     *float64
	Elevation    *float64
	Battery      *float64
	Signal       *float64
	GatePosition *float64
}

type Calibration struct {
	ID              int64
	UserName        string
	OldSensorHeight float64
	NewSensorHeight float64
	OldOffset       float64
	NewOffset       float64
	ReferenceLevel  *float64
	Note            string
	CreatedAt       time.Time
}

type Command struct {
	ID         string
	StationID  int64
	UserName   string
	Command    string
	Value      *string
	Seq        int
	Status     string
	ResultCode *int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type Alarm struct {
	ID          int64
	StationID   int64
	StationCode string
	StationName string
	Kind        string
	Code        string
	Severity    string
	Message     string
	Value       *float64
	TriggeredAt time.Time
	ClearedAt   *time.Time
}

type AuditEntry struct {
	ID        int64
	UserName  string
	Action    string
	Entity    string
	EntityID  string
	Detail    json.RawMessage
	IP        string
	CreatedAt time.Time
}
