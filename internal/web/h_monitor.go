package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"awlr/internal/core"
	"awlr/internal/store"
)

// ---- Dashboard (peta) ----

// visibleStations mengembalikan stasiun aktif yang boleh diakses pengguna yang sedang masuk.
func (s *Server) visibleStations(r *http.Request) ([]*store.Station, error) {
	list, err := s.Store.ListStations(r.Context(), true)
	if err != nil {
		return nil, err
	}
	u := currentUser(r)
	out := list[:0]
	for _, st := range list {
		if u.CanAccess(st.ID) {
			out = append(out, st)
		}
	}
	return out, nil
}

func (s *Server) stationViews(r *http.Request) ([]core.StationView, error) {
	list, err := s.visibleStations(r)
	if err != nil {
		return nil, err
	}
	out := make([]core.StationView, 0, len(list))
	for _, st := range list {
		out = append(out, s.Svc.View(st))
	}
	return out, nil
}

// stationFor mencari stasiun dari URL dan memastikan pengguna boleh mengaksesnya.
func (s *Server) stationFor(r *http.Request) (*store.Station, error) {
	st, err := s.Store.StationByCode(r.Context(), chi.URLParam(r, "code"))
	if err != nil {
		return nil, err
	}
	if !currentUser(r).CanAccess(st.ID) {
		return nil, store.ErrNotFound
	}
	return st, nil
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	views, err := s.stationViews(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "dashboard.html", Page{Title: "Peta Stasiun", Active: "peta",
		Scripts: []string{"vendor/leaflet.js", "js/dashboard.js"}, Data: map[string]any{"Stations": views}})
}

func (s *Server) apiStations(w http.ResponseWriter, r *http.Request) {
	views, err := s.stationViews(r)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Gagal memuat stasiun"})
		return
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) apiLatestAlarm(w http.ResponseWriter, r *http.Request) {
	active := true
	alarms, total, err := s.Store.ListAlarms(r.Context(), store.AlarmFilter{
		StationIDs: currentUser(r).AccessIDs(), Active: &active, Limit: 1,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Gagal memuat alarm"})
		return
	}
	var latest *store.Alarm
	if len(alarms) > 0 {
		latest = &alarms[0]
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": total, "latest": latest})
}

// apiSparklines: elevasi 24 jam (rata-rata 20 menit) untuk semua stasiun yang terlihat.
func (s *Server) apiSparklines(w http.ResponseWriter, r *http.Request) {
	list, err := s.visibleStations(r)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Gagal memuat grafik"})
		return
	}
	ids := make([]int64, 0, len(list))
	for _, st := range list {
		ids = append(ids, st.ID)
	}
	to := time.Now()
	from := to.Add(-24 * time.Hour)
	data, err := s.Store.SparkAll(r.Context(), ids, from, 20*time.Minute)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Gagal memuat grafik"})
		return
	}
	type spark struct {
		TS   []int64    `json:"ts"`
		Elev []*float64 `json:"elevation"`
	}
	out := map[string]any{"from": from.Unix(), "to": to.Unix()}
	series := map[string]spark{}
	for _, st := range list {
		sp := spark{TS: []int64{}, Elev: []*float64{}}
		for _, p := range data[st.ID] {
			sp.TS = append(sp.TS, p.TS.Unix())
			sp.Elev = append(sp.Elev, r3(p.Elevation))
		}
		series[st.Code] = sp
	}
	out["series"] = series
	writeJSON(w, http.StatusOK, out)
}

// ---- Monitoring ----

func (s *Server) monitoringIndex(w http.ResponseWriter, r *http.Request) {
	list, err := s.visibleStations(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if len(list) == 0 {
		s.render(w, r, http.StatusOK, "monitoring_empty.html", Page{Title: "Monitoring", Active: "monitoring"})
		return
	}
	http.Redirect(w, r, "/monitoring/"+list[0].Code, http.StatusSeeOther)
}

type monitoringData struct {
	Station      *store.Station
	View         core.StationView
	Stations     []core.StationView
	Tab          string
	Calibrations []store.Calibration
	Commands     []core.CommandView
	Topic        string
	Stale        int
}

func (s *Server) monitoring(w http.ResponseWriter, r *http.Request) {
	st, err := s.stationFor(r)
	if s.notFound(w, r, err) {
		return
	}
	if !st.IsActive {
		s.errorPage(w, r, http.StatusNotFound, "Stasiun nonaktif", "Stasiun ini sedang dinonaktifkan oleh Administrator.")
		return
	}
	views, err := s.stationViews(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	tab := r.URL.Query().Get("tab")
	if tab != "pintu" && tab != "kalibrasi" {
		tab = "grafik"
	}
	if tab == "pintu" && !st.IsGate() {
		tab = "grafik"
	}
	d := monitoringData{Station: st, View: s.Svc.View(st), Stations: views, Tab: tab,
		Topic: s.Svc.Runtime().TopicPrefix + "/" + st.Code, Stale: s.Svc.StaleSeconds()}
	if d.Calibrations, err = s.Store.ListCalibrations(r.Context(), st.ID, 20); err != nil {
		s.serverError(w, r, err)
		return
	}
	if st.IsGate() {
		cmds, err := s.Store.ListCommands(r.Context(), st.ID, 10)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, c := range cmds {
			d.Commands = append(d.Commands, s.Svc.CommandView(c, st.Code))
		}
	}
	s.render(w, r, http.StatusOK, "monitoring.html", Page{Title: st.Name, Active: "monitoring",
		Scripts: []string{"vendor/uPlot.iife.min.js", "js/monitoring.js"}, Data: d})
}

// parseRange membaca from/to (RFC3339). Bawaan 24 jam terakhir, maksimal 366 hari.
func parseRange(r *http.Request) (time.Time, time.Time, error) {
	now := time.Now()
	to, from := now, now.Add(-24*time.Hour)
	if v := r.URL.Query().Get("to"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return from, to, fmt.Errorf("Format tanggal akhir salah")
		}
		to = t
	}
	if v := r.URL.Query().Get("from"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return from, to, fmt.Errorf("Format tanggal awal salah")
		}
		from = t
	} else {
		from = to.Add(-24 * time.Hour)
	}
	if !from.Before(to) {
		return from, to, fmt.Errorf("Tanggal awal harus sebelum tanggal akhir")
	}
	if to.Sub(from) > 366*24*time.Hour {
		return from, to, fmt.Errorf("Rentang maksimal 1 tahun")
	}
	return from, to, nil
}

// bucketFor menentukan perataan data agar grafik tetap ringan.
func bucketFor(from, to time.Time) time.Duration {
	d := to.Sub(from)
	switch {
	case d <= 2*24*time.Hour:
		return 0
	case d <= 14*24*time.Hour:
		return 5 * time.Minute
	case d <= 62*24*time.Hour:
		return 30 * time.Minute
	default:
		return 3 * time.Hour
	}
}

func (s *Server) apiStation(w http.ResponseWriter, r *http.Request) *store.Station {
	st, err := s.stationFor(r)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Stasiun tidak ditemukan"})
		return nil
	}
	return st
}

func (s *Server) apiSeries(w http.ResponseWriter, r *http.Request) {
	st := s.apiStation(w, r)
	if st == nil {
		return
	}
	from, to, err := parseRange(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	bucket := bucketFor(from, to)
	pts, err := s.Store.Series(r.Context(), st.ID, from, to, bucket)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Gagal memuat data grafik"})
		return
	}
	ts := make([]int64, 0, len(pts))
	elev := make([]*float64, 0, len(pts))
	gp := make([]*float64, 0, len(pts))
	for _, p := range pts {
		ts = append(ts, p.TS.Unix())
		elev = append(elev, r3(p.Elevation))
		gp = append(gp, r1(p.GatePosition))
	}
	resp := map[string]any{"ts": ts, "elevation": elev, "bucketMinutes": int(bucket.Minutes()),
		"from": from.Unix(), "to": to.Unix()}
	if st.IsGate() {
		resp["gatePosition"] = gp
	}
	writeJSON(w, http.StatusOK, resp)
}

func r3(p *float64) *float64 { return rnd(p, 1000) }
func r2(p *float64) *float64 { return rnd(p, 100) }
func r1(p *float64) *float64 { return rnd(p, 10) }
func rnd(p *float64, n float64) *float64 {
	if p == nil {
		return nil
	}
	v := float64(int64(*p*n+sign(*p)*0.5)) / n
	return &v
}
func sign(f float64) float64 {
	if f < 0 {
		return -1
	}
	return 1
}

func (s *Server) apiHistory(w http.ResponseWriter, r *http.Request) {
	st := s.apiStation(w, r)
	if st == nil {
		return
	}
	from, to, err := parseRange(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	per := 50
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pts, total, err := s.Store.HistoryPage(r.Context(), st.ID, from, to, per, (page-1)*per)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Gagal memuat riwayat"})
		return
	}
	rows := make([]map[string]any, 0, len(pts))
	for _, p := range pts {
		rows = append(rows, map[string]any{"ts": p.TS.Unix(), "elevation": r3(p.Elevation), "distance": r3(p.Distance),
			"battery": r2(p.Battery), "signal": r1(p.Signal), "gatePosition": r1(p.GatePosition)})
	}
	pages := (total + per - 1) / per
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "total": total, "page": page, "pages": pages, "perPage": per})
}

func pow10(n int) float64 {
	f := 1.0
	for i := 0; i < n; i++ {
		f *= 10
	}
	return f
}

// ---- Kendali pintu ----

func (s *Server) apiCommand(w http.ResponseWriter, r *http.Request) {
	st := s.apiStation(w, r)
	if st == nil {
		return
	}
	var body struct {
		Command string `json:"command"`
		Value   any    `json:"value"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Format permintaan salah"})
		return
	}
	val := ""
	if body.Value != nil {
		val = fmt.Sprint(body.Value)
	}
	c, err := s.Svc.SendCommand(r.Context(), currentUser(r), st, body.Command, val)
	if err != nil {
		if ce, ok := err.(*core.CommandError); ok {
			writeJSON(w, http.StatusConflict, map[string]string{"error": ce.Msg})
			return
		}
		s.Log.Error("kirim perintah", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Gagal mengirim perintah"})
		return
	}
	s.audit(r, "perintah_pintu", "station", st.Code, map[string]any{"perintah": c.Command, "nilai": c.Value, "id": c.ID})
	writeJSON(w, http.StatusOK, s.Svc.CommandView(*c, st.Code))
}

func (s *Server) apiCommands(w http.ResponseWriter, r *http.Request) {
	st := s.apiStation(w, r)
	if st == nil {
		return
	}
	cmds, err := s.Store.ListCommands(r.Context(), st.ID, 10)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Gagal memuat riwayat perintah"})
		return
	}
	out := make([]core.CommandView, 0, len(cmds))
	for _, c := range cmds {
		out = append(out, s.Svc.CommandView(c, st.Code))
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- Kalibrasi (Administrator dan Operator) ----

func parseNum(v string) (float64, error) {
	v = strings.TrimSpace(strings.ReplaceAll(v, ",", "."))
	if v == "" {
		return 0, fmt.Errorf("kosong")
	}
	return strconv.ParseFloat(v, 64)
}

func (s *Server) calibrate(w http.ResponseWriter, r *http.Request) {
	st, err := s.stationFor(r)
	if s.notFound(w, r, err) {
		return
	}
	back := "/monitoring/" + st.Code + "?tab=kalibrasi"
	failTo := func(msg string) {
		setFlash(w, msg, true)
		http.Redirect(w, r, back, http.StatusSeeOther)
	}
	method := r.PostFormValue("method")
	height := st.SensorHeight
	offset := st.LevelOffset
	var ref *float64
	switch method {
	case "papan":
		v, err := parseNum(r.PostFormValue("reference"))
		if err != nil {
			failTo("Isi bacaan papan duga dalam meter, contoh 1,25.")
			return
		}
		if st.Live.Distance == nil {
			failTo("Belum ada data jarak dari sensor. Tunggu perangkat mengirim data, atau gunakan cara isi manual.")
			return
		}
		ref = &v
		// Elevasi baru harus sama dengan bacaan papan duga: tinggi - jarak + koreksi = papan
		offset = v - (height - *st.Live.Distance)
	case "koreksi":
		cm, err := parseNum(r.PostFormValue("level_offset_cm"))
		if err != nil {
			failTo("Isi koreksi dalam cm, contoh 10 atau -10.")
			return
		}
		if cm < -10000 || cm > 10000 {
			failTo("Koreksi harus antara -10.000 dan 10.000 cm.")
			return
		}
		offset = cm / 100
	case "manual":
		h, err1 := parseNum(r.PostFormValue("sensor_height"))
		cm, err2 := parseNum(r.PostFormValue("level_offset_cm"))
		if err1 != nil || err2 != nil {
			failTo("Isi tinggi sensor (m) dan koreksi (cm) dengan angka. Koreksi boleh 0.")
			return
		}
		if h <= 0 || h > 1000 {
			failTo("Tinggi sensor harus lebih dari 0 dan paling tinggi 1.000 meter.")
			return
		}
		if cm < -10000 || cm > 10000 {
			failTo("Koreksi harus antara -10.000 dan 10.000 cm.")
			return
		}
		height, offset = h, cm/100
	default:
		failTo("Pilih cara kalibrasi.")
		return
	}
	offset = float64(int64(offset*1000+sign(offset)*0.5)) / 1000
	recompute := r.PostFormValue("recompute") == "1" && currentUser(r).IsAdmin()
	note := strings.TrimSpace(r.PostFormValue("note"))
	if len(note) > 300 {
		note = note[:300]
	}
	if err := s.Store.UpdateCalibration(r.Context(), st, currentUser(r).ID, height, offset, ref, note, recompute); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "kalibrasi", "station", st.Code, map[string]any{
		"tinggi_lama": st.SensorHeight, "tinggi_baru": height, "koreksi_lama": st.LevelOffset, "koreksi_baru": offset,
		"papan_duga": ref, "hitung_ulang_riwayat": recompute,
	})
	s.Svc.Reevaluate(r.Context(), st.ID)
	msg := "Kalibrasi tersimpan. Elevasi berikutnya dihitung dengan nilai baru."
	if recompute {
		msg = "Kalibrasi tersimpan dan seluruh data riwayat sudah dihitung ulang."
	}
	redirectFlash(w, r, back, msg)
}

// gateSetpoint: admin dan operator mengubah setpoint AUTO dan batas bukaan langsung dari tab Pintu Air.
func (s *Server) gateSetpoint(w http.ResponseWriter, r *http.Request) {
	st, err := s.stationFor(r)
	if s.notFound(w, r, err) {
		return
	}
	back := "/monitoring/" + st.Code + "?tab=pintu"
	if !st.IsGate() {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	failTo := func(msg string) {
		setFlash(w, msg, true)
		http.Redirect(w, r, back, http.StatusSeeOther)
	}
	opt := func(k string) (*float64, bool) {
		if strings.TrimSpace(r.PostFormValue(k)) == "" {
			return nil, true
		}
		v, err := parseNum(r.PostFormValue(k))
		return &v, err == nil
	}
	hi, ok1 := opt("auto_sp_high")
	lo, ok2 := opt("auto_sp_low")
	gmin, err1 := parseNum(r.PostFormValue("gate_min"))
	gmax, err2 := parseNum(r.PostFormValue("gate_max"))
	switch {
	case !ok1 || !ok2 || err1 != nil || err2 != nil:
		failTo("Isi tinggi air (meter) dan bukaan (%) dengan angka, contoh 2,40.")
		return
	case (hi == nil) != (lo == nil):
		failTo("Isi kedua tinggi air sekaligus, atau kosongkan keduanya.")
		return
	case hi != nil && *lo >= *hi:
		failTo("Tinggi air untuk menutup harus lebih kecil dari tinggi air untuk membuka.")
		return
	case gmin < 0 || gmax > 100 || gmin >= gmax:
		failTo("Bukaan harus 0 sampai 100%, dan bukaan paling besar harus lebih dari bukaan paling kecil.")
		return
	}
	old := *st
	st.AutoSPHigh, st.AutoSPLow, st.GateMin, st.GateMax = hi, lo, gmin, gmax
	if eqPtr(old.AutoSPHigh, hi) && eqPtr(old.AutoSPLow, lo) && old.GateMin == gmin && old.GateMax == gmax {
		redirectFlash(w, r, back, "Tidak ada yang berubah.")
		return
	}
	if err := s.Store.UpdateStation(r.Context(), st); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ubah_setpoint", "station", st.Code, map[string]any{
		"atas_lama": old.AutoSPHigh, "atas_baru": hi, "bawah_lama": old.AutoSPLow, "bawah_baru": lo,
		"bukaan_min": gmin, "bukaan_max": gmax,
	})
	if err := s.Svc.PushSettings(st); err != nil {
		failTo("Aturan tersimpan, tetapi belum sampai ke alat di lapangan (" + err.Error() + "). Simpan ulang saat stasiun online.")
		return
	}
	redirectFlash(w, r, back, "Aturan tersimpan dan sedang dikirim ke alat di lapangan.")
}

// ---- Alarm ----

func (s *Server) alarms(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	stations, err := s.visibleStations(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var stationID int64
	for _, st := range stations {
		if st.Code == q.Get("stasiun") {
			stationID = st.ID
		}
	}
	yes := true
	active, _, err := s.Store.ListAlarms(r.Context(), store.AlarmFilter{StationID: stationID, StationIDs: currentUser(r).AccessIDs(), Active: &yes})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	no := false
	page, _ := strconv.Atoi(q.Get("hal"))
	if page < 1 {
		page = 1
	}
	per := 25
	hist, total, err := s.Store.ListAlarms(r.Context(), store.AlarmFilter{StationID: stationID, StationIDs: currentUser(r).AccessIDs(), Active: &no, Limit: per, Offset: (page - 1) * per})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "alarms.html", Page{Title: "Alarm", Active: "alarm", Scripts: []string{"js/alarms.js"}, Data: map[string]any{
		"Active": active, "History": hist, "Stations": stations, "Filter": q.Get("stasiun"),
		"Page": page, "Pages": (total + per - 1) / per, "Total": total,
	}})
}

// ---- Realtime (Server-Sent Events) ----

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming tidak didukung", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	u := currentUser(r)
	// Operator hanya menerima event dari stasiun yang ditugaskan kepadanya.
	allowed := func() map[string]bool {
		if u.IsAdmin() {
			return nil
		}
		ids, err := s.Store.UserStationIDs(r.Context(), u.ID)
		if err == nil {
			u.StationIDs = ids
		}
		m := map[string]bool{}
		if list, err := s.Store.ListStations(r.Context(), false); err == nil {
			for _, st := range list {
				if u.StationIDs[st.ID] {
					m[st.Code] = true
				}
			}
		}
		return m
	}
	codes := allowed()
	ch := s.Hub.Subscribe()
	defer s.Hub.Unsubscribe(ch)
	fmt.Fprint(w, "retry: 3000\n\n")
	fl.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			raw := msg.Raw
			if codes != nil {
				if msg.Station != "" && !codes[msg.Station] {
					continue
				}
				if msg.Type == "alarms" { // hitung ulang khusus stasiun milik operator
					n, _ := s.Store.CountActiveAlarmsIn(r.Context(), u.AccessIDs())
					raw, _ = json.Marshal(map[string]any{"type": "alarms", "data": map[string]int{"active": n}})
				}
			}
			fmt.Fprintf(w, "data: %s\n\n", raw)
			fl.Flush()
		case <-ping.C:
			codes = allowed()
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}
