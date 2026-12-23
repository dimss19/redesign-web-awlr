package web

import (
	"encoding/csv"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"awlr/internal/store"

	"github.com/go-pdf/fpdf"
	"github.com/xuri/excelize/v2"
)

// Unduh riwayat stasiun sebagai PDF, Excel, atau CSV. Isi dan tampilan mengikuti
// Pengaturan > Laporan (format bawaan administrator, atau format milik operator).

type expCol struct {
	Label string
	Short string // judul pendek untuk tabel PDF
	Dec   int
	Get   func(p store.Point) *float64
}

func exportCols(st *store.Station, cfg ReportCfg) []expCol {
	cols := []expCol{{"Elevasi muka air (m)", "Elevasi (m)", 3, func(p store.Point) *float64 { return p.Elevation }}}
	if cfg.Columns["distance"] {
		cols = append(cols, expCol{"Jarak sensor ke muka air (m)", "Jarak sensor (m)", 3, func(p store.Point) *float64 { return p.Distance }})
	}
	if cfg.Columns["battery"] {
		cols = append(cols, expCol{"Baterai (V)", "Baterai (V)", 2, func(p store.Point) *float64 { return p.Battery }})
	}
	if cfg.Columns["signal"] {
		cols = append(cols, expCol{"Sinyal (%)", "Sinyal (%)", 0, func(p store.Point) *float64 { return p.Signal }})
	}
	if cfg.Columns["gate"] && st.IsGate() {
		cols = append(cols, expCol{"Posisi pintu (%)", "Pintu (%)", 1, func(p store.Point) *float64 { return p.GatePosition }})
	}
	return cols
}

func fmtDec(v float64, dec int, sep string) string {
	s := strconv.FormatFloat(v, 'f', dec, 64)
	if sep == "," {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// reportReq: permintaan satu unduhan.
type reportReq struct {
	From, To time.Time
	Period   string // harian | mingguan | bulanan | tahunan | rentang
	Interval string // kunci reportIntervals
	View     bool   // PDF dibuka di browser, bukan diunduh
	Preview  bool   // pratinjau dari Pengaturan
	Zone     tzZone // zona waktu pengguna
}

var periodLabels = map[string]string{"harian": "Laporan Harian", "mingguan": "Laporan Mingguan", "bulanan": "Laporan Bulanan", "tahunan": "Laporan Tahunan", "rentang": "Rentang Khusus"}

const (
	maxRawRows = 300000 // batas data mentah per unduhan Excel/CSV
	autoRawMax = 100000 // "otomatis": di atas ini dirata-rata per jam
	pdfMaxRows = 1500   // tabel PDF tetap layak dibaca
)

var monthsID = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

// dateID: tanggal panjang bahasa Indonesia; t sudah dalam zona yang diinginkan.
func dateID(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), monthsID[t.Month()-1], t.Year())
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	st, err := s.stationFor(r)
	if s.notFound(w, r, err) {
		return
	}
	from, to, err := parseRange(r)
	if err != nil {
		s.errorPage(w, r, http.StatusBadRequest, "Rentang tidak valid", err.Error()+".")
		return
	}
	q := r.URL.Query()
	cfg := s.reportFor(r)
	req := reportReq{From: from, To: to, Period: q.Get("periode"), Interval: q.Get("interval"), View: q.Get("view") == "1", Zone: userZone(r)}
	if _, ok := periodLabels[req.Period]; !ok {
		req.Period = "rentang"
	}
	if intervalOf(req.Interval) < 0 {
		req.Interval = cfg.Interval
	}
	switch q.Get("format") {
	case "pdf":
		s.writeReportPDF(w, r, st, cfg, req)
	case "xlsx":
		s.writeTable(w, r, st, cfg, req, true)
	default:
		s.writeTable(w, r, st, cfg, req, false)
	}
}

func fileName(st *store.Station, req reportReq, ext string) string {
	// nama stasiun jadi aman untuk nama file: selain huruf/angka diganti "_"
	name := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return '_'
	}, st.Name)
	return fmt.Sprintf("laporan_%s_%s_%s.%s", name, req.From.In(req.Zone.Loc).Format("20060102"), req.To.In(req.Zone.Loc).Format("20060102"), ext)
}

// rowsFor mengambil baris data sesuai pilihan isi data. Mengembalikan kunci isi data yang benar-benar dipakai.
func (s *Server) rowsFor(r *http.Request, st *store.Station, req reportReq, maxRows int) ([]store.Point, string, int, error) {
	_, total, err := s.Store.HistoryPage(r.Context(), st.ID, req.From, req.To, 1, 0)
	if err != nil {
		return nil, "", 0, err
	}
	key := req.Interval
	if key == "auto" {
		key = "raw"
		if total > autoRawMax {
			key = "1h"
		}
	}
	bucket := intervalOf(key)
	// Terlalu banyak baris: naikkan selang rata-rata sampai muat.
	for _, iv := range reportIntervals[2:] {
		n := total
		if bucket > 0 {
			n = int(req.To.Sub(req.From) / bucket)
		}
		if n <= maxRows {
			break
		}
		if iv.D > bucket {
			key, bucket = iv.Key, iv.D
		}
	}
	rows, err := s.Store.Series(r.Context(), st.ID, req.From, req.To, bucket)
	return rows, key, total, err
}

func dataLabel(key string) string {
	if key == "raw" {
		return "Data mentah"
	}
	return intervalLabel(key)
}

func (s *Server) writeTable(w http.ResponseWriter, r *http.Request, st *store.Station, cfg ReportCfg, req reportReq, xlsx bool) {
	rows, key, total, err := s.rowsFor(r, st, req, maxRawRows)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	// Data mentah diminta tegas: jangan diam-diam diganti rata-rata.
	if req.Interval == "raw" && key != "raw" {
		s.errorPage(w, r, http.StatusBadRequest, "Data terlalu banyak",
			fmt.Sprintf("Periode ini berisi %d baris data mentah (batas %d). Pilih isi data rata-rata per jam atau per hari.", total, maxRawRows))
		return
	}
	format := "csv"
	if xlsx {
		format = "xlsx"
	}
	s.audit(r, "ekspor_riwayat", "station", st.Code, map[string]any{"format": format, "baris": len(rows), "periode": req.Period, "isi": key})
	if xlsx {
		s.writeXLSX(w, r, st, cfg, req, rows, key)
	} else {
		writeCSV(w, st, cfg, req, rows)
	}
}

func writeCSV(w http.ResponseWriter, st *store.Station, cfg ReportCfg, req reportReq, rows []store.Point) {
	cols := exportCols(st, cfg)
	tl := cfg.TimeLayout()
	name := fileName(st, req, "csv")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write([]byte("\xEF\xBB\xBF")) // BOM agar Excel membaca UTF-8
	cw := csv.NewWriter(w)
	cw.Comma = rune(cfg.Sep[0])
	hdr := []string{"Waktu (" + req.Zone.Code + ")"}
	for _, c := range cols {
		hdr = append(hdr, c.Label)
	}
	_ = cw.Write(hdr)
	for _, p := range rows {
		rec := []string{p.TS.In(req.Zone.Loc).Format(tl)}
		for _, col := range cols {
			if v := col.Get(p); v != nil {
				rec = append(rec, fmtDec(*v, col.Dec, cfg.Decimal))
			} else {
				rec = append(rec, "")
			}
		}
		_ = cw.Write(rec)
	}
	cw.Flush()
}

func (s *Server) writeXLSX(w http.ResponseWriter, r *http.Request, st *store.Station, cfg ReportCfg, req reportReq, rows []store.Point, key string) {
	cols := exportCols(st, cfg)
	tl := cfg.TimeLayout()
	name := fileName(st, req, "xlsx")

	f := excelize.NewFile()
	defer f.Close()
	sheet := "Laporan"
	f.SetSheetName("Sheet1", sheet)
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	_ = sw.SetColWidth(1, 1, 22)
	_ = sw.SetColWidth(2, len(cols)+1, 20)
	accent := cfg.Accent
	big, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 14, Color: accent}})
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	muted, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Color: "5B6B82"}})
	hdrStyle, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{accent}}})
	org1, org2 := kopNames(cfg, s.brandFor(r))
	meta := [][]any{{excelize.Cell{StyleID: big, Value: org1}}}
	for _, v := range []string{org2, cfg.Address, cfg.Contact} {
		if v != "" {
			meta = append(meta, []any{excelize.Cell{StyleID: muted, Value: v}})
		}
	}
	meta = append(meta, []any{},
		[]any{excelize.Cell{StyleID: bold, Value: cfg.Title}},
		[]any{"Stasiun", st.Name},
		[]any{"Lokasi", st.Location},
		[]any{"Periode", periodLabels[req.Period] + ": " + req.From.In(req.Zone.Loc).Format(tl) + " s/d " + req.To.In(req.Zone.Loc).Format(tl) + " " + req.Zone.Code},
		[]any{"Isi data", dataLabel(key)},
		[]any{})
	row := 1
	for _, m := range meta {
		c, _ := excelize.CoordinatesToCellName(1, row)
		_ = sw.SetRow(c, m)
		row++
	}
	hdr := []any{excelize.Cell{StyleID: hdrStyle, Value: "Waktu (" + req.Zone.Code + ")"}}
	for _, c := range cols {
		hdr = append(hdr, excelize.Cell{StyleID: hdrStyle, Value: c.Label})
	}
	c, _ := excelize.CoordinatesToCellName(1, row)
	_ = sw.SetRow(c, hdr)
	row++
	for _, p := range rows {
		vals := []any{p.TS.In(req.Zone.Loc).Format(tl)}
		for _, col := range cols {
			if v := col.Get(p); v != nil {
				vals = append(vals, *rnd(v, pow10(col.Dec)))
			} else {
				vals = append(vals, "")
			}
		}
		c, _ := excelize.CoordinatesToCellName(1, row)
		_ = sw.SetRow(c, vals)
		row++
	}
	if err := sw.Flush(); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_ = f.Write(w)
}

// kopNames: baris nama instansi pada kop. Kosong = nama aplikasi.
func kopNames(cfg ReportCfg, b Brand) (string, string) {
	if cfg.Org1 != "" {
		return cfg.Org1, cfg.Org2
	}
	org2 := cfg.Org2
	if org2 == "" {
		org2 = b.Tagline
	}
	return b.Name, org2
}

// reportLogo: logo yang dicetak di kop, nil bila tanpa logo.
func reportLogo(cfg ReportCfg, b Brand) ([]byte, string) {
	switch {
	case cfg.LogoSrc == "none":
		return nil, ""
	case cfg.LogoSrc == "custom" && len(cfg.logo) > 0:
		if cfg.logoType == "image/jpeg" {
			return cfg.logo, "JPG"
		}
		return cfg.logo, "PNG"
	}
	return logoForPrint(b)
}

func hexRGB(h string) (int, int, int) {
	v, _ := strconv.ParseUint(h, 16, 32)
	return int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)
}

// ---- PDF ----

// fitText memotong teks dengan "..." agar muat di lebar sel.
func fitText(pdf *fpdf.Fpdf, tr func(string) string, s string, w float64) string {
	if pdf.GetStringWidth(tr(s)) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && pdf.GetStringWidth(tr(string(r)+"...")) > w {
		r = r[:len(r)-1]
	}
	return string(r) + "..."
}

func ifStr(c bool, a string, b ...string) string {
	if c {
		return a
	}
	if len(b) > 0 {
		return b[0]
	}
	return ""
}

func ifInt(c bool, a, b int) int {
	if c {
		return a
	}
	return b
}

func drawPDFChart(pdf *fpdf.Fpdf, tr func(string) string, pts []store.Point, th []store.AlertThreshold,
	x, y, w, h float64, from, to time.Time, dec string, accent [3]int, loc *time.Location) {
	padL, padB := 14.0, 7.0
	px, py, pw, ph := x+padL, y, w-padL-2, h-padB
	pdf.SetFillColor(250, 251, 254)
	pdf.Rect(px, py, pw, ph, "F")

	lo, hi := math.Inf(1), math.Inf(-1)
	for _, p := range pts {
		if p.Elevation != nil {
			lo, hi = math.Min(lo, *p.Elevation), math.Max(hi, *p.Elevation)
		}
	}
	for _, t := range th {
		lo, hi = math.Min(lo, t.Value), math.Max(hi, t.Value)
	}
	if math.IsInf(lo, 1) {
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(110, 122, 140)
		pdf.SetXY(px, py+ph/2-3)
		pdf.CellFormat(pw, 6, tr("Belum ada data pada rentang ini."), "", 0, "C", false, 0, "")
		return
	}
	if hi-lo < 0.2 {
		lo, hi = lo-0.1, hi+0.1
	}
	pad := (hi - lo) * 0.08
	lo, hi = lo-pad, hi+pad
	sy := func(v float64) float64 { return py + ph - (v-lo)/(hi-lo)*ph }
	t0, t1 := float64(from.Unix()), float64(to.Unix())
	sx := func(t time.Time) float64 { return px + (float64(t.Unix())-t0)/(t1-t0)*pw }

	// Grid dan label sumbu
	pdf.SetFont("Helvetica", "", 7)
	pdf.SetLineWidth(0.15)
	for i := 0; i <= 4; i++ {
		v := lo + (hi-lo)*float64(i)/4
		yy := sy(v)
		pdf.SetDrawColor(222, 228, 238)
		pdf.Line(px, yy, px+pw, yy)
		pdf.SetTextColor(110, 122, 140)
		pdf.SetXY(x, yy-2)
		pdf.CellFormat(padL-1.5, 4, fmtDec(v, 2, dec), "", 0, "R", false, 0, "")
	}
	layout := "02/01 15.04"
	if to.Sub(from) > 3*24*time.Hour {
		layout = "02/01/06"
	}
	for i := 0; i <= 5; i++ {
		t := from.Add(time.Duration(float64(to.Sub(from)) * float64(i) / 5))
		xx := sx(t)
		pdf.SetDrawColor(222, 228, 238)
		pdf.Line(xx, py, xx, py+ph)
		pdf.SetTextColor(110, 122, 140)
		pdf.SetXY(xx-12, py+ph+1.2)
		pdf.CellFormat(24, 4, t.In(loc).Format(layout), "", 0, "C", false, 0, "")
	}

	// Batas siaga
	colors := map[string][3]int{"waspada": {214, 158, 0}, "siaga": {232, 112, 20}, "awas": {214, 40, 30}}
	for _, t := range th {
		c := colors[t.Level]
		pdf.SetDrawColor(c[0], c[1], c[2])
		pdf.SetLineWidth(0.3)
		pdf.SetDashPattern([]float64{1.4, 1}, 0)
		yy := sy(t.Value)
		pdf.Line(px, yy, px+pw, yy)
		pdf.SetDashPattern([]float64{}, 0)
		pdf.SetTextColor(c[0], c[1], c[2])
		pdf.SetFont("Helvetica", "B", 6.5)
		pdf.SetXY(px+pw-40, yy-3.6)
		pdf.CellFormat(39, 3.4, tr(t.Label+" "+fmtDec(t.Value, 2, dec)+" m"), "", 0, "R", false, 0, "")
	}

	// Garis elevasi (putus bila ada celah data)
	pdf.SetDrawColor(accent[0], accent[1], accent[2])
	pdf.SetLineWidth(0.45)
	var lx, ly float64
	have := false
	for _, p := range pts {
		if p.Elevation == nil {
			have = false
			continue
		}
		xx, yy := sx(p.TS), sy(*p.Elevation)
		if have {
			pdf.Line(lx, ly, xx, yy)
		}
		lx, ly, have = xx, yy, true
	}
	pdf.SetDrawColor(200, 210, 225)
	pdf.SetLineWidth(0.2)
	pdf.Rect(px, py, pw, ph, "D")
}
