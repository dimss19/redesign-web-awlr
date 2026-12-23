package core

import (
	"encoding/json"
	"math"
	"time"

	"awlr/internal/store"
)

// StationView adalah bentuk data stasiun yang dikirim ke browser (JSON) dan dipakai template.
type StationView struct {
	Code       string                 `json:"code"`
	Name       string                 `json:"name"`
	Kind       string                 `json:"kind"`
	KindLabel  string                 `json:"kindLabel"`
	Location   string                 `json:"location"`
	Lat        float64                `json:"lat"`
	Lng        float64                `json:"lng"`
	Online     bool                   `json:"online"`
	LastSeen   *time.Time             `json:"lastSeen"`
	Elevation  *float64               `json:"elevation"`
	Distance   *float64               `json:"distance"`
	Battery    *float64               `json:"battery"`
	Signal     *float64               `json:"signal"`
	Alert      string                 `json:"alert"`
	AlertLabel string                 `json:"alertLabel"`
	Thresholds []store.AlertThreshold `json:"thresholds"`
	ScaleMax   float64                `json:"scaleMax"` // tinggi sensor ke dasar + koreksi: batas atas skala animasi
	Gate       *GateView              `json:"gate,omitempty"`
}

type GateView struct {
	Mode            string   `json:"mode"`
	Status          string   `json:"status"`
	Motor           string   `json:"motor"`
	Position        *float64 `json:"position"`
	LimitOpen       bool     `json:"limitOpen"`
	LimitClose      bool     `json:"limitClose"`
	InterlockOK     bool     `json:"interlockOk"`
	InterlockCode   int      `json:"interlockCode"`
	InterlockReason string   `json:"interlockReason"`
	GateMin         float64  `json:"gateMin"`
	GateMax         float64  `json:"gateMax"`
	SettingsApplied *bool    `json:"settingsApplied"`
}

// InterlockReasons memetakan kode interlock / penolakan PLC ke kalimat yang mudah dipahami.
var InterlockReasons = map[int]string{
	0:  "Siap",
	1:  "Tombol darurat di lapangan sedang ditekan",
	2:  "Pengatur motor pintu mengalami gangguan",
	3:  "Sambungan ke pengatur motor pintu terputus",
	4:  "Sensor ujung buka dan tutup menyala bersamaan, perlu dicek petugas",
	5:  "Pintu sudah mentok ke arah yang diminta",
	6:  "Bukaan yang diminta di luar batas yang diizinkan",
	7:  "Gangguan sebelumnya belum dibereskan petugas",
	8:  "Baterai terlalu lemah untuk menggerakkan pintu",
	10: "Pintu sedang diatur otomatis",
	11: "Pintu sedang diatur dari panel di lapangan",
	12: "Perintah terlambat sampai ke alat",
	13: "Perintah tidak dikenali alat",
	14: "Perintah lain masih berjalan",
}

func InterlockReason(code int) string {
	if r, ok := InterlockReasons[code]; ok {
		return r
	}
	return "Ditolak alat (kode " + itoa(code) + ")"
}

func (s *Service) View(st *store.Station) StationView {
	l := st.Live
	v := StationView{
		Code: st.Code, Name: st.Name, Kind: st.Kind, KindLabel: st.KindLabel(), Location: st.Location,
		Lat: st.Latitude, Lng: st.Longitude, Online: l.IsOnline(time.Now(), s.StaleSeconds()),
		LastSeen: l.LastSeen, Elevation: round3(l.Elevation), Distance: round3(l.Distance),
		Battery: round2(l.Battery), Signal: round0(l.Signal), Thresholds: st.Thresholds(),
		ScaleMax: st.SensorHeight + st.LevelOffset,
	}
	if v.Thresholds == nil {
		v.Thresholds = []store.AlertThreshold{}
	}
	if v.Distance != nil && *v.Distance < 0 {
		*v.Distance = 0 // jarak minus = gangguan sensor; elevasi boleh minus
	}
	if v.Elevation != nil {
		v.Alert = st.AlertLevel(*v.Elevation)
	}
	v.AlertLabel = store.AlertLabel(v.Alert)
	if st.IsGate() {
		g := &GateView{
			Mode: deref(l.GateMode), Status: deref(l.GateStatus), Motor: deref(l.Motor),
			Position: round1(l.GatePosition), GateMin: st.GateMin, GateMax: st.GateMax,
			LimitOpen: l.LimitOpen != nil && *l.LimitOpen, LimitClose: l.LimitClose != nil && *l.LimitClose,
			InterlockOK: l.InterlockOK == nil || *l.InterlockOK,
		}
		if l.InterlockCode != nil {
			g.InterlockCode = *l.InterlockCode
		}
		if !g.InterlockOK {
			g.InterlockReason = InterlockReason(g.InterlockCode)
		}
		g.SettingsApplied = settingsApplied(st)
		v.Gate = g
	}
	return v
}

// DesiredSettings adalah setpoint yang dikirim ke PLC.
type DesiredSettings struct {
	SPHigh *float64 `json:"sp_hi"`
	SPLow  *float64 `json:"sp_lo"`
	GPMin  float64  `json:"gp_min"`
	GPMax  float64  `json:"gp_max"`
}

func desired(st *store.Station) DesiredSettings {
	return DesiredSettings{SPHigh: st.AutoSPHigh, SPLow: st.AutoSPLow, GPMin: st.GateMin, GPMax: st.GateMax}
}

// settingsApplied: nil = PLC belum pernah melapor balik, true/false = cocok atau belum.
func settingsApplied(st *store.Station) *bool {
	if len(st.Live.AppliedSettings) == 0 {
		return nil
	}
	var got DesiredSettings
	if err := json.Unmarshal(st.Live.AppliedSettings, &got); err != nil {
		return nil
	}
	want := desired(st)
	ok := eqp(want.SPHigh, got.SPHigh) && eqp(want.SPLow, got.SPLow) && eq(want.GPMin, got.GPMin) && eq(want.GPMax, got.GPMax)
	return &ok
}

func eq(a, b float64) bool { return math.Abs(a-b) < 0.0005 }
func eqp(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return eq(*a, *b)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func roundN(p *float64, n float64) *float64 {
	if p == nil {
		return nil
	}
	v := math.Round(*p*n) / n
	return &v
}
func round0(p *float64) *float64 { return roundN(p, 1) }
func round1(p *float64) *float64 { return roundN(p, 10) }
func round2(p *float64) *float64 { return roundN(p, 100) }
func round3(p *float64) *float64 { return roundN(p, 1000) }

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// StationCode dipakai hub untuk menyaring event per pengguna.
func (v StationView) StationCode() string { return v.Code }

// StationCode dipakai hub untuk menyaring event per pengguna.
func (c CommandView) StationCode() string { return c.Station }
