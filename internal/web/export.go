package web

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"image"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"awlr/internal/store"

	"github.com/go-pdf/fpdf"
	"github.com/xuri/excelize/v2"
)

// Unduh riwayat stasiun sebagai CSV, Excel, atau PDF. Kolom, tanda desimal,
// pemisah, format waktu, dan judul mengikuti Pengaturan > Format Unduhan Data.

type expCol struct {
	Label string
	Short string // judul pendek untuk tabel PDF
	Dec   int
	Get   func(p store.Point) *float64
}

func exportCols(st *store.Station, cfg ExportCfg) []expCol {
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
	format := r.URL.Query().Get("format")
	if format != "xlsx" && format != "pdf" {
		format = "csv"
	}
	cfg := s.ExportCfg(r.Context())
	cols := exportCols(st, cfg)
	name := fmt.Sprintf("riwayat_%s_%s_%s", st.Code, from.In(wib).Format("20060102"), to.In(wib).Format("20060102"))

	if format == "pdf" {
		s.exportPDF(w, r, st, cfg, cols, from, to, name)
		return
	}
	pts, _, err := s.Store.HistoryPage(r.Context(), st.ID, from, to, 0, 0)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ekspor_riwayat", "station", st.Code, map[string]any{"format": format, "baris": len(pts)})
	tl := cfg.TimeLayout()

	if format == "xlsx" {
		f := excelize.NewFile()
		defer f.Close()
		sheet := "Riwayat"
		f.SetSheetName("Sheet1", sheet)
		sw, err := f.NewStreamWriter(sheet)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		_ = sw.SetColWidth(1, 1, 22)
		_ = sw.SetColWidth(2, len(cols)+1, 20)
		bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 14, Color: "0A2353"}})
		hdrStyle, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
			Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"0F3D8C"}}})
		brand := s.brandFor(r)
		meta := [][]any{
			{excelize.Cell{StyleID: bold, Value: brand.Name}},
			{cfg.Title},
			{"Stasiun", fmt.Sprintf("%s (%s)", st.Name, st.Code)},
			{"Lokasi", st.Location},
			{"Periode", from.In(wib).Format(tl) + " s/d " + to.In(wib).Format(tl) + " WIB"},
			{},
		}
		row := 1
		for _, m := range meta {
			c, _ := excelize.CoordinatesToCellName(1, row)
			_ = sw.SetRow(c, m)
			row++
		}
		hdr := []any{excelize.Cell{StyleID: hdrStyle, Value: "Waktu (WIB)"}}
		for _, c := range cols {
			hdr = append(hdr, excelize.Cell{StyleID: hdrStyle, Value: c.Label})
		}
		c, _ := excelize.CoordinatesToCellName(1, row)
		_ = sw.SetRow(c, hdr)
		row++
		for i := len(pts) - 1; i >= 0; i-- {
			p := pts[i]
			vals := []any{p.TS.In(wib).Format(tl)}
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
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.xlsx"`)
		_ = f.Write(w)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	_, _ = w.Write([]byte("\xEF\xBB\xBF")) // BOM agar Excel membaca UTF-8
	cw := csv.NewWriter(w)
	cw.Comma = rune(cfg.Sep[0])
	hdr := []string{"Waktu (WIB)"}
	for _, c := range cols {
		hdr = append(hdr, c.Label)
	}
	_ = cw.Write(hdr)
	for i := len(pts) - 1; i >= 0; i-- {
		p := pts[i]
		rec := []string{p.TS.In(wib).Format(tl)}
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

// ---- PDF ----

const pdfMaxRows = 1500

var pdfBuckets = []time.Duration{0, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour,
	3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

func bucketLabel(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return "per hari"
	case d >= time.Hour:
		return fmt.Sprintf("per %d jam", int(d.Hours()))
	default:
		return fmt.Sprintf("per %d menit", int(d.Minutes()))
	}
}

func (s *Server) exportPDF(w http.ResponseWriter, r *http.Request, st *store.Station, cfg ExportCfg, cols []expCol, from, to time.Time, name string) {
	ctx := r.Context()
	_, total, err := s.Store.HistoryPage(ctx, st.ID, from, to, 1, 0)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	// Tabel PDF dibatasi agar tetap layak dibaca: rentang panjang dirata-rata.
	bucket := time.Duration(0)
	span := to.Sub(from)
	if total > pdfMaxRows {
		for _, b := range pdfBuckets[1:] {
			bucket = b
			if int(span/b) <= pdfMaxRows {
				break
			}
		}
	}
	rows, err := s.Store.Series(ctx, st.ID, from, to, bucket)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	chart, err := s.Store.Series(ctx, st.ID, from, to, bucketFor(from, to))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ekspor_riwayat", "station", st.Code, map[string]any{"format": "pdf", "baris": len(rows)})

	brand := s.brandFor(r)
	tl := cfg.TimeLayout()
	pdf := fpdf.New("P", "mm", "A4", "")
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetMargins(12, 12, 12)
	pdf.SetAutoPageBreak(false, 14)
	pdf.SetTitle(cfg.Title+" - "+st.Name, true)
	pdf.SetAuthor(brand.Name, true)
	pdf.AliasNbPages("{nb}")
	generated := time.Now().In(wib).Format(tl)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-11)
		pdf.SetFont("Helvetica", "", 7.5)
		pdf.SetTextColor(110, 122, 140)
		pdf.CellFormat(95, 5, tr(brand.Name+"  |  Dicetak "+generated+" WIB"), "", 0, "L", false, 0, "")
		pdf.CellFormat(91, 5, fmt.Sprintf("Halaman %d dari {nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AddPage()

	// Kop: logo operator + nama + judul
	x0, y0 := 12.0, 12.0
	textX := x0
	if logo, kind := logoForPrint(brand); logo != nil {
		if cfgImg, _, err := image.DecodeConfig(bytes.NewReader(logo)); err == nil && cfgImg.Height > 0 {
			h := 20.0
			wd := h * float64(cfgImg.Width) / float64(cfgImg.Height)
			if wd > 40 {
				wd, h = 40, 40*float64(cfgImg.Height)/float64(cfgImg.Width)
			}
			pdf.RegisterImageOptionsReader("logo", fpdf.ImageOptions{ImageType: kind}, bytes.NewReader(logo))
			pdf.ImageOptions("logo", x0, y0, wd, h, false, fpdf.ImageOptions{ImageType: kind}, 0, "")
			textX = x0 + wd + 5
		}
	}
	pdf.SetXY(textX, y0+1)
	pdf.SetFont("Helvetica", "B", 15)
	pdf.SetTextColor(10, 35, 83)
	pdf.CellFormat(0, 7, tr(brand.Name), "", 2, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 10.5)
	pdf.SetTextColor(60, 72, 90)
	pdf.CellFormat(0, 5.5, tr(cfg.Title), "", 2, "L", false, 0, "")
	if brand.Tagline != "" {
		pdf.SetFont("Helvetica", "", 8.5)
		pdf.SetTextColor(110, 122, 140)
		pdf.CellFormat(0, 5, tr(brand.Tagline), "", 2, "L", false, 0, "")
	}
	pdf.SetDrawColor(15, 61, 140)
	pdf.SetLineWidth(0.6)
	pdf.Line(12, 35, 198, 35)

	// Identitas stasiun (dipakai juga di kotak "Informasi stasiun")
	info := [][2]string{
		{"Stasiun", fmt.Sprintf("%s (%s)", st.Name, st.Code)},
		{"Lokasi", st.Location},
		{"Koordinat", fmt.Sprintf("%.6f, %.6f", st.Latitude, st.Longitude)},
		{"Periode", from.In(wib).Format(tl) + "  s/d  " + to.In(wib).Format(tl) + " WIB"},
	}

	// Kotak info stasiun di sisi kiri kop: menampilkan semua baris info.
	pdf.SetXY(12, 39)
	pdf.Rect(12, 39, 92, 18, "F")
	pdf.SetXY(14, 40.5)
	pdf.SetFont("Helvetica", "B", 8.5)
	pdf.SetTextColor(110, 122, 140)
	pdf.CellFormat(84, 3, tr("Informasi stasiun"), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 8.5)
	pdf.SetTextColor(20, 30, 50)
	for i, kv := range info {
		if i >= 3 || kv[1] == "" {
			continue
		}
		pdf.SetXY(14, 44.5+float64(i)*4)
		pdf.CellFormat(84, 4, tr(kv[1]), "", 0, "L", false, 0, "")
	}
	pdf.SetXY(108, 39)
	pdf.Rect(108, 39, 76, 18, "F")
	pdf.SetXY(110, 40.5)
	pdf.SetFont("Helvetica", "B", 8.5)
	pdf.SetTextColor(110, 122, 140)
	pdf.CellFormat(72, 3, tr("Periode"), "", 1, "L", false, 0, "")
	for _, kv := range info {
		if kv[0] == "Periode" {
			pdf.SetXY(110, 44.5)
			pdf.CellFormat(72, 4, tr(kv[1]), "", 1, "R", false, 0, "")
		}
	}

	// Garis pemisah antara kop (dengan kotak info) dan bagian isi
	pdf.SetXY(12, 62)
	pdf.SetDrawColor(222, 228, 238)
	pdf.SetLineWidth(0.3)
	pdf.Line(12, 62, 198, 62)

	// Identitas stasiun (dipakai juga di kotak "Informasi stasiun")
	for _, kv := range info {
		if kv[1] == "" {
			continue
		}
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(110, 122, 140)
		pdf.CellFormat(26, 5, tr(kv[0]), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 9)
		pdf.SetTextColor(20, 30, 50)
		pdf.CellFormat(0, 5, tr(kv[1]), "", 1, "L", false, 0, "")
	}
	pdf.SetY(66)

	// Ringkasan
	var mn, mx, sum float64
	n := 0
	for _, p := range chart {
		if p.Elevation == nil {
			continue
		}
		v := *p.Elevation
		if n == 0 || v < mn {
			mn = v
		}
		if n == 0 || v > mx {
			mx = v
		}
		sum += v
		n++
	}
	pdf.Ln(3)
	y := pdf.GetY()
	boxes := [][2]string{{"Terendah", "-"}, {"Tertinggi", "-"}, {"Rata-rata", "-"}, {"Jumlah data", strconv.Itoa(total)}}
	if n > 0 {
		boxes[0][1] = fmtDec(mn, 2, cfg.Decimal) + " m"
		boxes[1][1] = fmtDec(mx, 2, cfg.Decimal) + " m"
		boxes[2][1] = fmtDec(sum/float64(n), 2, cfg.Decimal) + " m"
	}
	bw := (186.0 - 3*4) / 4
	for i, b := range boxes {
		x := 12 + float64(i)*(bw+4)
		pdf.SetFillColor(240, 244, 250)
		pdf.RoundedRect(x, y, bw, 15, 2, "1234", "F")
		pdf.SetXY(x+4, y+2.5)
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(110, 122, 140)
		pdf.CellFormat(bw-8, 4, tr(b[0]), "", 2, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 12)
		pdf.SetTextColor(10, 35, 83)
		pdf.CellFormat(bw-8, 6, tr(b[1]), "", 0, "L", false, 0, "")
	}

	// Grafik elevasi
	y += 21
	pdf.SetXY(12, y)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetTextColor(20, 30, 50)
	pdf.CellFormat(0, 5, tr("Grafik Elevasi Muka Air"), "", 1, "L", false, 0, "")
	drawPDFChart(pdf, tr, chart, st.Thresholds(), 12, y+7, 186, 62, from, to, cfg.Decimal)

	// Tabel
	y += 76
	pdf.SetXY(12, y)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetTextColor(20, 30, 50)
	title := "Tabel Data"
	if bucket > 0 {
		title += " (rata-rata " + bucketLabel(bucket) + ")"
	}
	pdf.CellFormat(0, 5, tr(title), "", 1, "L", false, 0, "")
	if bucket > 0 {
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(110, 122, 140)
		pdf.CellFormat(0, 4.5, tr(fmt.Sprintf("Data mentah berjumlah %d baris, diringkas agar laporan tetap ringkas. Unduh CSV atau Excel untuk data lengkap.", total)), "", 1, "L", false, 0, "")
	}
	pdf.Ln(1.5)

	timeW := 40.0
	colW := (186 - timeW) / float64(len(cols))
	header := func() {
		pdf.SetFillColor(15, 61, 140)
		pdf.SetTextColor(255, 255, 255)
		pdf.SetFont("Helvetica", "B", 8.5)
		pdf.CellFormat(timeW, 7, tr("Waktu (WIB)"), "", 0, "L", true, 0, "")
		for i, c := range cols {
			ln := 0
			if i == len(cols)-1 {
				ln = 1
			}
			pdf.CellFormat(colW, 7, tr(c.Short), "", ln, "R", true, 0, "")
		}
		pdf.SetFont("Helvetica", "", 8.5)
		pdf.SetTextColor(30, 40, 60)
	}
	header()
	rowH := 5.6
	if len(rows) == 0 {
		pdf.SetTextColor(110, 122, 140)
		pdf.CellFormat(186, 8, tr("Belum ada data pada rentang ini."), "", 1, "C", false, 0, "")
	}
	for i, p := range rows {
		if pdf.GetY()+rowH > 297-16 {
			pdf.AddPage()
			header()
		}
		fill := i%2 == 1
		pdf.SetFillColor(244, 247, 252)
		pdf.CellFormat(timeW, rowH, " "+p.TS.In(wib).Format(tl), "", 0, "L", fill, 0, "")
		for j, c := range cols {
			txt := "-"
			if v := c.Get(p); v != nil {
				txt = fmtDec(*v, c.Dec, cfg.Decimal)
			}
			ln := 0
			if j == len(cols)-1 {
				ln = 1
			}
			pdf.CellFormat(colW, rowH, txt+" ", "", ln, "R", fill, 0, "")
		}
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	if r.URL.Query().Get("view") != "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.pdf"`)
	}
	_, _ = w.Write(buf.Bytes())
}

func drawPDFChart(pdf *fpdf.Fpdf, tr func(string) string, pts []store.Point, th []store.AlertThreshold,
	x, y, w, h float64, from, to time.Time, dec string) {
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
		pdf.CellFormat(24, 4, t.In(wib).Format(layout), "", 0, "C", false, 0, "")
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
	pdf.SetDrawColor(15, 61, 140)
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
