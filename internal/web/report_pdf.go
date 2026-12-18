package web

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"awlr/internal/store"

	"github.com/go-pdf/fpdf"
)

// reportPDF menyusun laporan PDF bagian demi bagian: kop, judul & informasi,
// ringkasan, grafik, tabel, dan pengesahan. Tampilan mengikuti ReportCfg.
type reportPDF struct {
	*fpdf.Fpdf
	tr         func(string) string
	cfg        ReportCfg
	req        reportReq
	st         *store.Station
	brand      Brand
	m, cw, pw  float64
	bottom     float64
	ar, ag, ab int
	org1, org2 string
	tl         string
}

func (s *Server) writeReportPDF(w http.ResponseWriter, r *http.Request, st *store.Station, cfg ReportCfg, req reportReq) {
	rows, key, total, err := s.rowsFor(r, st, req, pdfMaxRows)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	chart, err := s.Store.Series(r.Context(), st.ID, req.From, req.To, bucketFor(req.From, req.To))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !req.Preview {
		s.audit(r, "ekspor_riwayat", "station", st.Code, map[string]any{"format": "pdf", "baris": len(rows), "periode": req.Period, "isi": key})
	}
	who := ""
	if u := currentUser(r); u != nil {
		who = u.Name
	}
	d := newReportPDF(cfg, req, st, s.brandFor(r))
	printed := time.Now().In(req.Zone.Loc)
	d.frame(printed, who)
	d.AddPage()
	d.kop()
	d.titleInfo(key, total)
	if cfg.ShowSummary {
		d.summary(chart)
	}
	if cfg.ShowChart {
		chartH := math.Min(70, d.cw*0.36)
		d.ensure(chartH + 16)
		d.section("Grafik Elevasi Muka Air")
		y := d.GetY()
		drawPDFChart(d.Fpdf, d.tr, chart, st.Thresholds(), d.m, y, d.cw, chartH, req.From, req.To, cfg.Decimal, [3]int{d.ar, d.ag, d.ab}, req.Zone.Loc)
		d.SetY(y + chartH + 6)
	}
	if cfg.ShowTable {
		d.table(rows, key)
	}
	if cfg.SignOn {
		d.sign(printed)
	}

	var buf bytes.Buffer
	if err := d.Output(&buf); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	disp := "attachment"
	if req.View {
		disp = "inline"
	}
	w.Header().Set("Content-Disposition", disp+`; filename="`+fileName(st, req, "pdf")+`"`)
	_, _ = w.Write(buf.Bytes())
}

func newReportPDF(cfg ReportCfg, req reportReq, st *store.Station, brand Brand) *reportPDF {
	size := reportPapers[cfg.Paper]
	pdf := fpdf.NewCustom(&fpdf.InitType{OrientationStr: cfg.Orient, UnitStr: "mm", Size: fpdf.SizeType{Wd: size[0], Ht: size[1]}})
	d := &reportPDF{Fpdf: pdf, tr: pdf.UnicodeTranslatorFromDescriptor(""), cfg: cfg, req: req, st: st, brand: brand, m: 15, tl: cfg.TimeLayout()}
	var ph float64
	d.pw, ph = pdf.GetPageSize()
	d.cw = d.pw - 2*d.m
	d.bottom = ph - 15
	d.ar, d.ag, d.ab = hexRGB(cfg.Accent)
	d.org1, d.org2 = kopNames(cfg, brand)
	pdf.SetMargins(d.m, d.m, d.m)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle(cfg.Title+" - "+st.Name, true)
	pdf.SetAuthor(d.org1, true)
	pdf.AliasNbPages("{nb}")
	return d
}

// frame: kepala halaman (mulai halaman 2) dan kaki halaman (semua halaman).
func (d *reportPDF) frame(printed time.Time, who string) {
	_, ph := d.GetPageSize()
	d.SetHeaderFunc(func() {
		if d.PageNo() == 1 {
			return
		}
		d.SetFont("Helvetica", "B", 8)
		d.SetTextColor(d.ar, d.ag, d.ab)
		d.SetXY(d.m, 8)
		d.CellFormat(d.cw/2, 4, d.tr(d.org1), "", 0, "L", false, 0, "")
		d.SetFont("Helvetica", "", 8)
		d.SetTextColor(110, 122, 140)
		d.CellFormat(d.cw/2, 4, d.tr(d.cfg.Title+"  |  "+d.st.Name), "", 0, "R", false, 0, "")
		d.SetDrawColor(210, 218, 230)
		d.SetLineWidth(0.2)
		d.Line(d.m, 13, d.pw-d.m, 13)
	})
	d.SetFooterFunc(func() {
		y := ph - 11
		d.SetDrawColor(210, 218, 230)
		d.SetLineWidth(0.2)
		d.Line(d.m, y, d.pw-d.m, y)
		d.SetFont("Helvetica", "", 7.5)
		d.SetTextColor(110, 122, 140)
		d.SetXY(d.m, y+1.5)
		left := d.cfg.Footer
		if left == "" {
			left = d.org1
		}
		if d.req.Preview {
			left = "PRATINJAU FORMAT  |  " + left
		}
		d.CellFormat(d.cw*0.42, 4, d.tr(left), "", 0, "L", false, 0, "")
		d.CellFormat(d.cw*0.38, 4, d.tr("Dicetak "+printed.Format(d.tl)+" "+d.req.Zone.Code+ifStr(who != "", " oleh "+who)), "", 0, "C", false, 0, "")
		d.CellFormat(d.cw*0.20, 4, fmt.Sprintf("Halaman %d dari {nb}", d.PageNo()), "", 0, "R", false, 0, "")
	})
}

// ensure pindah ke halaman baru bila sisa ruang kurang dari h mm.
func (d *reportPDF) ensure(h float64) bool {
	if d.GetY()+h > d.bottom {
		d.AddPage()
		d.SetY(17)
		return true
	}
	return false
}

func (d *reportPDF) section(t string) {
	d.ensure(14)
	d.SetX(d.m)
	d.SetFont("Helvetica", "B", 10.5)
	d.SetTextColor(d.ar, d.ag, d.ab)
	d.CellFormat(d.cw, 6, d.tr(t), "", 1, "L", false, 0, "")
	d.SetDrawColor(d.ar, d.ag, d.ab)
	d.SetLineWidth(0.4)
	d.Line(d.m, d.GetY(), d.m+18, d.GetY())
	d.Ln(2.5)
}

func (d *reportPDF) kop() {
	brand := d.brand
	y := d.m
	logo, kind := reportLogo(d.cfg, brand)
	logoW, logoH := 0.0, 22.0
	if logo != nil {
		if ic, _, err := image.DecodeConfig(bytes.NewReader(logo)); err == nil && ic.Height > 0 {
			logoW = logoH * float64(ic.Width) / float64(ic.Height)
			if logoW > 36 {
				logoW, logoH = 36, 36*float64(ic.Height)/float64(ic.Width)
			}
			d.RegisterImageOptionsReader("logo", fpdf.ImageOptions{ImageType: kind}, bytes.NewReader(logo))
			d.ImageOptions("logo", d.m, y, logoW, logoH, false, fpdf.ImageOptions{ImageType: kind}, 0, "")
		}
	}
	lines := []struct {
		txt   string
		style string
		size  float64
	}{{d.org1, "B", 15}, {d.org2, "B", 11.5}, {d.cfg.Address, "", 9}, {d.cfg.Contact, "", 9}}
	if d.cfg.KopStyle == "resmi" {
		lines[0].txt = strings.ToUpper(lines[0].txt)
	}
	tx, tw, align := d.m, d.cw, "C"
	if d.cfg.KopStyle == "modern" {
		align = "L"
		if logoW > 0 {
			tx, tw = d.m+logoW+5, d.cw-logoW-5
		}
	} else if logoW > 0 {
		tx, tw = d.m+logoW+3, d.cw-2*(logoW+3) // teks tetap di tengah halaman
	}
	ty := y + 0.5
	for i, l := range lines {
		if l.txt == "" {
			continue
		}
		d.SetFont("Helvetica", l.style, l.size)
		if i == 0 {
			d.SetTextColor(d.ar, d.ag, d.ab)
		} else if i == 1 {
			d.SetTextColor(30, 40, 60)
		} else {
			d.SetTextColor(90, 102, 120)
		}
		h := l.size * 0.48
		d.SetXY(tx, ty)
		d.CellFormat(tw, h, d.tr(l.txt), "", 0, align, false, 0, "")
		ty += h + 0.6
	}
	y = math.Max(ty, y+logoH) + 2.5
	if d.cfg.KopStyle == "resmi" {
		d.SetDrawColor(20, 24, 32)
		d.SetLineWidth(0.9)
		d.Line(d.m, y, d.pw-d.m, y)
		d.SetLineWidth(0.25)
		d.Line(d.m, y+1.3, d.pw-d.m, y+1.3)
		y += 6
	} else {
		d.SetFillColor(d.ar, d.ag, d.ab)
		d.Rect(d.m, y, d.cw, 1.2, "F")
		y += 6
	}

	d.SetY(y)
}

func (d *reportPDF) titleInfo(key string, total int) {
	y := d.GetY()
	titleAlign := "C"
	if d.cfg.KopStyle == "modern" {
		titleAlign = "L"
	}
	d.SetXY(d.m, y)
	d.SetFont("Helvetica", "B", 13)
	d.SetTextColor(20, 30, 50)
	d.CellFormat(d.cw, 6.5, d.tr(strings.ToUpper(d.cfg.Title)), "", 2, titleAlign, false, 0, "")
	d.SetFont("Helvetica", "", 9.5)
	d.SetTextColor(90, 102, 120)
	period := periodLabels[d.req.Period] + "  |  " + dateID(d.req.From.In(d.req.Zone.Loc))
	if dateID(d.req.From.In(d.req.Zone.Loc)) != dateID(d.req.To.In(d.req.Zone.Loc)) {
		period += " s/d " + dateID(d.req.To.In(d.req.Zone.Loc))
	}
	d.CellFormat(d.cw, 5, d.tr(period), "", 2, titleAlign, false, 0, "")
	y = d.GetY() + 4

	// ---- Informasi ----
	info := [][2][2]string{
		{{"Stasiun", d.st.Name}, {"Periode", d.req.From.In(d.req.Zone.Loc).Format(d.tl) + " s/d " + d.req.To.In(d.req.Zone.Loc).Format("15:04:05") + " " + d.req.Zone.Code}},
		{{"Kode", d.st.Code}, {"Isi data", dataLabel(key)}},
		{{"Lokasi", ifStr(d.st.Location != "", d.st.Location, "-")}, {"Jumlah data", strconv.Itoa(total) + " baris data mentah"}},
		{{"Koordinat", fmt.Sprintf("%.6f, %.6f", d.st.Latitude, d.st.Longitude)}, {"Jenis", d.st.KindLabel()}},
	}
	half := d.cw / 2
	lw := 24.0
	d.SetLineWidth(0.2)
	d.SetDrawColor(214, 222, 234)
	for i, row := range info {
		yy := y + float64(i)*6.4
		for j, kv := range row {
			x := d.m + float64(j)*half
			d.SetFillColor(243, 246, 251)
			d.Rect(x, yy, lw, 6.4, "FD")
			d.Rect(x+lw, yy, half-lw, 6.4, "D")
			d.SetXY(x+2, yy+1.2)
			d.SetFont("Helvetica", "", 8.5)
			d.SetTextColor(90, 102, 120)
			d.CellFormat(lw-3, 4, d.tr(kv[0]), "", 0, "L", false, 0, "")
			d.SetXY(x+lw+2, yy+1.2)
			d.SetFont("Helvetica", "B", 8.5)
			d.SetTextColor(20, 30, 50)
			d.CellFormat(half-lw-4, 4, d.tr(fitText(d.Fpdf, d.tr, kv[1], half-lw-4)), "", 0, "L", false, 0, "")
		}
	}
	y += float64(len(info))*6.4 + 6
	d.SetY(y)

}

func (d *reportPDF) summary(chart []store.Point) {
	d.section("Ringkasan")
	var lo, hi, last *store.Point
	var sum float64
	n := 0
	for i := range chart {
		p := &chart[i]
		if p.Elevation == nil {
			continue
		}
		if lo == nil || *p.Elevation < *lo.Elevation {
			lo = p
		}
		if hi == nil || *p.Elevation > *hi.Elevation {
			hi = p
		}
		last = p
		sum += *p.Elevation
		n++
	}
	boxes := [][3]string{{"Terendah", "-", ""}, {"Tertinggi", "-", ""}, {"Rata-rata", "-", ""}, {"Terakhir", "-", ""}}
	if n > 0 {
		stamp := func(p *store.Point) string { return p.TS.In(d.req.Zone.Loc).Format("02/01/2006 15:04") }
		boxes[0] = [3]string{"Terendah", fmtDec(*lo.Elevation, 2, d.cfg.Decimal) + " m", stamp(lo)}
		boxes[1] = [3]string{"Tertinggi", fmtDec(*hi.Elevation, 2, d.cfg.Decimal) + " m", stamp(hi)}
		boxes[2] = [3]string{"Rata-rata", fmtDec(sum/float64(n), 2, d.cfg.Decimal) + " m", "seluruh periode"}
		boxes[3] = [3]string{"Terakhir", fmtDec(*last.Elevation, 2, d.cfg.Decimal) + " m", stamp(last)}
	}
	y := d.GetY()
	bw := (d.cw - 3*4) / 4
	for i, b := range boxes {
		x := d.m + float64(i)*(bw+4)
		d.SetFillColor(243, 246, 251)
		d.RoundedRect(x, y, bw, 19, 2, "1234", "F")
		d.SetFillColor(d.ar, d.ag, d.ab)
		d.Rect(x, y+3, 1, 13, "F")
		d.SetXY(x+4, y+2.5)
		d.SetFont("Helvetica", "", 8)
		d.SetTextColor(90, 102, 120)
		d.CellFormat(bw-6, 4, d.tr(b[0]), "", 2, "L", false, 0, "")
		d.SetFont("Helvetica", "B", 13)
		d.SetTextColor(20, 30, 50)
		d.CellFormat(bw-6, 6.5, d.tr(b[1]), "", 2, "L", false, 0, "")
		d.SetFont("Helvetica", "", 7.5)
		d.SetTextColor(110, 122, 140)
		d.CellFormat(bw-6, 4, d.tr(b[2]), "", 0, "L", false, 0, "")
	}
	d.SetY(y + 25)
}

func (d *reportPDF) table(rows []store.Point, key string) {
	d.section("Tabel Data")
	cols := exportCols(d.st, d.cfg)
	if key != d.req.Interval && d.req.Interval != "auto" {
		d.SetFont("Helvetica", "", 8)
		d.SetTextColor(110, 122, 140)
		d.CellFormat(d.cw, 4.5, d.tr(fmt.Sprintf("Periode panjang: tabel diringkas menjadi %s agar laporan tetap ringkas. Unduh Excel atau CSV untuk data lengkap.", strings.ToLower(dataLabel(key)))), "", 1, "L", false, 0, "")
		d.Ln(1)
	}
	timeW := 42.0
	colW := (d.cw - timeW) / float64(len(cols))
	rowH := 5.8
	header := func() {
		d.SetX(d.m)
		d.SetFillColor(d.ar, d.ag, d.ab)
		d.SetTextColor(255, 255, 255)
		d.SetFont("Helvetica", "B", 8.5)
		d.CellFormat(timeW, 7, d.tr(" Waktu ("+d.req.Zone.Code+")"), "", 0, "L", true, 0, "")
		for i, c := range cols {
			d.CellFormat(colW, 7, d.tr(c.Short+" "), "", ifInt(i == len(cols)-1, 1, 0), "R", true, 0, "")
		}
		d.SetFont("Helvetica", "", 8.5)
		d.SetTextColor(30, 40, 60)
	}
	header()
	if len(rows) == 0 {
		d.SetTextColor(110, 122, 140)
		d.CellFormat(d.cw, 9, d.tr("Belum ada data pada periode ini."), "", 1, "C", false, 0, "")
	}
	d.SetDrawColor(226, 232, 241)
	for i, p := range rows {
		if d.ensure(rowH) {
			header()
		}
		d.SetX(d.m)
		d.SetFillColor(246, 248, 252)
		fill := i%2 == 1
		d.CellFormat(timeW, rowH, " "+p.TS.In(d.req.Zone.Loc).Format(d.tl), "B", 0, "L", fill, 0, "")
		for j, c := range cols {
			txt := "-"
			if v := c.Get(p); v != nil {
				txt = fmtDec(*v, c.Dec, d.cfg.Decimal)
			}
			d.CellFormat(colW, rowH, txt+" ", "B", ifInt(j == len(cols)-1, 1, 0), "R", fill, 0, "")
		}
	}
	d.Ln(6)
}

func (d *reportPDF) sign(printed time.Time) {
	d.ensure(42)
	bx := d.pw - d.m - 72
	d.SetXY(bx, d.GetY()+2)
	d.SetFont("Helvetica", "", 9.5)
	d.SetTextColor(20, 30, 50)
	place := dateID(printed)
	if d.cfg.SignCity != "" {
		place = d.cfg.SignCity + ", " + place
	}
	d.CellFormat(72, 5, d.tr(place), "", 2, "C", false, 0, "")
	if d.cfg.SignRole != "" {
		d.CellFormat(72, 5, d.tr(d.cfg.SignRole), "", 2, "C", false, 0, "")
	}
	d.SetY(d.GetY() + 20)
	d.SetX(bx)
	d.SetFont("Helvetica", "BU", 9.5)
	name := d.cfg.SignName
	if name == "" {
		name = "(.................................)"
	}
	d.CellFormat(72, 5, d.tr(name), "", 2, "C", false, 0, "")
	if d.cfg.SignID != "" {
		d.SetFont("Helvetica", "", 9)
		d.CellFormat(72, 5, d.tr(d.cfg.SignID), "", 2, "C", false, 0, "")
	}
}
