package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"awlr/internal/store"
)

// Format laporan unduhan (PDF, Excel, CSV). Administrator mengatur format bawaan (owner 0);
// operator boleh membuat format sendiri yang menimpa format bawaan untuk dirinya.

// Kolom yang bisa dipilih untuk diunduh. Waktu dan elevasi selalu ada.
var exportColumns = []struct{ Key, Label string }{
	{"distance", "Jarak sensor ke muka air (m)"},
	{"battery", "Baterai (V)"},
	{"signal", "Sinyal (%)"},
	{"gate", "Posisi pintu (%)"},
}

var timeFormats = map[string]struct{ Layout, Label string }{
	"iso": {"2006-01-02 15:04:05", "2026-12-31 14:30:00"},
	"id":  {"02/01/2006 15:04:05", "31/12/2026 14:30:00"},
}

// Pilihan isi data: mentah atau rata-rata per selang waktu.
var reportIntervals = []struct {
	Key, Label string
	D          time.Duration
}{
	{"auto", "Otomatis (menyesuaikan panjang periode)", 0},
	{"raw", "Semua data mentah", 0},
	{"15m", "Rata-rata per 15 menit", 15 * time.Minute},
	{"1h", "Rata-rata per jam", time.Hour},
	{"1d", "Rata-rata per hari", 24 * time.Hour},
}

var reportAccents = []struct{ Key, Label string }{
	{"0F3D8C", "Biru tua"},
	{"1B6B45", "Hijau"},
	{"8C1C2B", "Merah marun"},
	{"334155", "Abu gelap"},
	{"111827", "Hitam"},
}

var reportPapers = map[string][2]float64{"A4": {210, 297}, "F4": {215, 330}, "Letter": {215.9, 279.4}}

type ReportCfg struct {
	// Kop laporan
	KopStyle string `json:"kop_style"` // resmi | modern
	LogoSrc  string `json:"logo_src"`  // app | custom | none
	Org1     string `json:"org1"`      // nama instansi
	Org2     string `json:"org2"`      // unit / sub instansi
	Address  string `json:"address"`
	Contact  string `json:"contact"`
	// Isi
	Title       string          `json:"title"`
	Accent      string          `json:"accent"`
	Paper       string          `json:"paper"`
	Orient      string          `json:"orient"` // P | L
	ShowSummary bool            `json:"show_summary"`
	ShowChart   bool            `json:"show_chart"`
	ShowTable   bool            `json:"show_table"`
	Interval    string          `json:"interval"`
	Columns     map[string]bool `json:"columns"`
	Decimal     string          `json:"decimal"`
	Sep         string          `json:"sep"`
	Time        string          `json:"time"`
	// Pengesahan
	SignOn   bool   `json:"sign_on"`
	SignCity string `json:"sign_city"`
	SignRole string `json:"sign_role"`
	SignName string `json:"sign_name"`
	SignID   string `json:"sign_id"`
	Footer   string `json:"footer"`

	logo     []byte // logo khusus laporan (LogoSrc == custom)
	logoType string
	Own      bool `json:"-"` // operator memakai format sendiri
	HasLogo  bool `json:"-"`
}

func defaultReport() ReportCfg {
	return ReportCfg{KopStyle: "resmi", LogoSrc: "app", Title: "Laporan Data Muka Air", Accent: "0F3D8C",
		Paper: "A4", Orient: "P", ShowSummary: true, ShowChart: true, ShowTable: true, Interval: "auto",
		Columns: map[string]bool{"distance": true, "battery": true, "signal": true, "gate": true},
		Decimal: ",", Sep: ";", Time: "iso", SignRole: "Petugas Pemantau"}
}

func (c ReportCfg) TimeLayout() string {
	if f, ok := timeFormats[c.Time]; ok {
		return f.Layout
	}
	return timeFormats["iso"].Layout
}

// normalize memastikan semua nilai valid (data lama, input form, atau JSON rusak).
func (c *ReportCfg) normalize() {
	d := defaultReport()
	pick := func(v *string, ok func(string) bool, def string) {
		if !ok(*v) {
			*v = def
		}
	}
	in := func(opts ...string) func(string) bool {
		return func(v string) bool {
			for _, o := range opts {
				if v == o {
					return true
				}
			}
			return false
		}
	}
	pick(&c.KopStyle, in("resmi", "modern"), d.KopStyle)
	pick(&c.LogoSrc, in("app", "custom", "none"), d.LogoSrc)
	pick(&c.Orient, in("P", "L"), d.Orient)
	pick(&c.Decimal, in(",", "."), d.Decimal)
	pick(&c.Sep, in(";", ","), d.Sep)
	pick(&c.Paper, func(v string) bool { _, ok := reportPapers[v]; return ok }, d.Paper)
	pick(&c.Time, func(v string) bool { _, ok := timeFormats[v]; return ok }, d.Time)
	pick(&c.Interval, func(v string) bool { return intervalOf(v) >= 0 }, d.Interval)
	pick(&c.Accent, func(v string) bool {
		for _, a := range reportAccents {
			if a.Key == v {
				return true
			}
		}
		return false
	}, d.Accent)
	if c.Decimal == "," && c.Sep == "," {
		c.Sep = ";"
	}
	if strings.TrimSpace(c.Title) == "" {
		c.Title = d.Title
	}
	if c.Columns == nil {
		c.Columns = map[string]bool{}
	}
	for _, p := range []*string{&c.Org1, &c.Org2, &c.Address, &c.Contact, &c.Title, &c.SignCity, &c.SignRole, &c.SignName, &c.SignID, &c.Footer} {
		*p = strings.TrimSpace(*p)
		if len(*p) > 160 {
			*p = (*p)[:160]
		}
	}
}

func intervalOf(key string) time.Duration {
	for _, i := range reportIntervals {
		if i.Key == key {
			return i.D
		}
	}
	return -1
}

func intervalLabel(key string) string {
	for _, i := range reportIntervals {
		if i.Key == key {
			return i.Label
		}
	}
	return key
}

func (s *Server) readReport(ctx context.Context, owner int64) (ReportCfg, bool, error) {
	row, err := s.Store.GetReport(ctx, owner)
	if errors.Is(err, store.ErrNotFound) {
		return ReportCfg{}, false, nil
	}
	if err != nil {
		return ReportCfg{}, false, err
	}
	c := defaultReport()
	if len(row.Data) > 0 {
		_ = json.Unmarshal(row.Data, &c)
	}
	c.logo, c.logoType, c.HasLogo = row.Logo, row.LogoType, len(row.Logo) > 0
	c.normalize()
	return c, true, nil
}

// reportFor: format laporan yang berlaku untuk pengguna yang sedang masuk.
func (s *Server) reportFor(r *http.Request) ReportCfg {
	ctx := r.Context()
	if u := currentUser(r); u != nil && !u.IsAdmin() {
		if c, ok, err := s.readReport(ctx, u.ID); err == nil && ok {
			c.Own = true
			return c
		}
	}
	if c, ok, err := s.readReport(ctx, 0); err == nil && ok {
		return c
	}
	c := defaultReport()
	c.normalize()
	return c
}

func reportOwner(r *http.Request) int64 {
	if u := currentUser(r); u != nil && !u.IsAdmin() {
		return u.ID
	}
	return 0
}

// reportFromForm membaca format dari form Pengaturan > Laporan. Logo baru (bila ada)
// dikembalikan terpisah agar bisa dipakai untuk pratinjau tanpa disimpan.
func reportFromForm(r *http.Request, base ReportCfg) (c ReportCfg, logo []byte, logoType, msg string) {
	f := r.PostFormValue
	on := func(k string) bool { return f(k) == "1" }
	c = ReportCfg{
		KopStyle: f("kop_style"), LogoSrc: f("logo_src"), Org1: f("org1"), Org2: f("org2"), Address: f("address"), Contact: f("contact"),
		Title: f("title"), Accent: f("accent"), Paper: f("paper"), Orient: f("orient"),
		ShowSummary: on("show_summary"), ShowChart: on("show_chart"), ShowTable: on("show_table"),
		Interval: f("interval"), Columns: map[string]bool{}, Decimal: f("decimal"), Sep: f("csv_sep"), Time: f("time_format"),
		SignOn: on("sign_on"), SignCity: f("sign_city"), SignRole: f("sign_role"), SignName: f("sign_name"), SignID: f("sign_id"),
		Footer: f("footer"),
	}
	for _, col := range exportColumns {
		c.Columns[col.Key] = on("col_" + col.Key)
	}
	if f("decimal") == "," && f("csv_sep") == "," {
		msg = "Desimal koma tidak bisa dipakai bersama pemisah kolom koma. Pilih titik koma sebagai pemisah."
		return
	}
	if !c.ShowSummary && !c.ShowChart && !c.ShowTable {
		msg = "Pilih minimal satu bagian laporan: ringkasan, grafik, atau tabel data."
		return
	}
	c.normalize()
	c.logo, c.logoType, c.HasLogo = base.logo, base.logoType, base.HasLogo
	if data, ct, m := readLogo(r, "report_logo"); m != "" {
		msg = m
		return
	} else if data != nil {
		logo, logoType = data, ct
		c.logo, c.logoType, c.HasLogo = data, ct, true
		c.LogoSrc = "custom"
	}
	if c.LogoSrc == "custom" && !c.HasLogo {
		msg = "Unggah file logo laporan, atau pilih logo aplikasi."
	}
	return
}

const reportBack = "/pengaturan?bagian=laporan"

func (s *Server) settingsReport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoBytes+256<<10)
	if err := r.ParseMultipartForm(maxLogoBytes + 128<<10); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		redirectFlashErr(w, r, reportBack, "Ukuran logo maksimal 1 MB.")
		return
	}
	owner := reportOwner(r)
	base, _, err := s.readReport(r.Context(), owner)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	c, logo, logoType, msg := reportFromForm(r, base)
	if msg != "" {
		redirectFlashErr(w, r, reportBack, msg)
		return
	}
	data, _ := json.Marshal(c)
	if err := s.Store.SetReport(r.Context(), owner, data, logo, logoType, false); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ubah_format_laporan", "config", "", map[string]any{"pemilik": ownerLabel(owner), "judul": c.Title, "kop": c.KopStyle, "kertas": c.Paper + " " + c.Orient})
	redirectFlash(w, r, reportBack, "Format laporan tersimpan. Unduhan berikutnya memakai format ini.")
}

func ownerLabel(owner int64) string {
	if owner == 0 {
		return "bawaan"
	}
	return "operator"
}

// settingsReportReset: operator kembali memakai format bawaan dari administrator.
func (s *Server) settingsReportReset(w http.ResponseWriter, r *http.Request) {
	owner := reportOwner(r)
	if owner == 0 {
		redirectFlash(w, r, reportBack, "Format bawaan tidak berubah.")
		return
	}
	if err := s.Store.DeleteReport(r.Context(), owner); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ubah_format_laporan", "config", "", map[string]any{"pemilik": "operator", "aksi": "kembali ke bawaan"})
	redirectFlash(w, r, reportBack, "Anda kembali memakai format laporan bawaan.")
}

// settingsReportPreview membuat PDF contoh dari isian form (belum disimpan).
func (s *Server) settingsReportPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoBytes+256<<10)
	_ = r.ParseMultipartForm(maxLogoBytes + 128<<10)
	base := s.reportFor(r)
	c, _, _, msg := reportFromForm(r, base)
	if msg != "" {
		s.errorPage(w, r, http.StatusBadRequest, "Pratinjau belum bisa dibuat", msg)
		return
	}
	stations, err := s.visibleStations(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var st *store.Station
	for _, x := range stations {
		if st == nil || x.Code == r.PostFormValue("preview_station") {
			st = x
		}
	}
	if st == nil {
		s.errorPage(w, r, http.StatusBadRequest, "Belum ada stasiun", "Pratinjau membutuhkan minimal satu stasiun.")
		return
	}
	z := userZone(r)
	to := time.Now().In(z.Loc)
	from := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, z.Loc).AddDate(0, 0, -6)
	s.writeReportPDF(w, r, st, c, reportReq{From: from, To: to, Period: "mingguan", Interval: c.Interval, View: true, Preview: true, Zone: z})
}
