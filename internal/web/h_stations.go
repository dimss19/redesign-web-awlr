package web

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"awlr/internal/core"
	"awlr/internal/store"
)

// ---- Stasiun ----

type stationRow struct {
	S    *store.Station
	View core.StationView
}

func (s *Server) stationList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListStations(r.Context(), false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	rows := make([]stationRow, 0, len(list))
	for _, st := range list {
		rows = append(rows, stationRow{st, s.Svc.View(st)})
	}
	s.render(w, r, http.StatusOK, "stations.html", Page{Title: "Kelola Stasiun", Active: "stasiun", Data: rows})
}

type stationForm struct {
	S       *store.Station
	IsNew   bool
	Errors  map[string]string
	Prefix  string
	Coord   string // isian lokasi apa adanya, ditampilkan lagi bila ada kesalahan
	Lok, No string // bagian kode stasiun
}

func (s *Server) renderStationForm(w http.ResponseWriter, r *http.Request, status int, f stationForm) {
	if f.Errors == nil {
		f.Errors = map[string]string{}
	}
	f.Prefix = s.Svc.Runtime().TopicPrefix
	if r.Method == http.MethodPost {
		f.Lok, f.No = r.PostFormValue("lokasi"), r.PostFormValue("nomor")
	} else if f.S != nil {
		f.Lok, f.No = codeParts(f.S.Code)
	}
	if f.Coord == "" && !f.IsNew && f.S != nil {
		f.Coord = strconv.FormatFloat(f.S.Latitude, 'f', 6, 64) + ", " + strconv.FormatFloat(f.S.Longitude, 'f', 6, 64)
	}
	title := "Ubah Stasiun"
	if f.IsNew {
		title = "Tambah Stasiun"
	}
	p := Page{Title: title, Active: "stasiun", Scripts: []string{"js/station-form.js"}, Data: f}
	if len(f.Errors) > 0 {
		p.FlashError = "Periksa kembali isian yang ditandai merah."
	}
	s.render(w, r, status, "station_form.html", p)
}

func (s *Server) stationNew(w http.ResponseWriter, r *http.Request) {
	s.renderStationForm(w, r, http.StatusOK, stationForm{S: &store.Station{Kind: store.KindAWLR, IsActive: true, GateMax: 100}, IsNew: true})
}

func (s *Server) stationEdit(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	st, err := s.Store.StationByID(r.Context(), id)
	if s.notFound(w, r, err) {
		return
	}
	s.renderStationForm(w, r, http.StatusOK, stationForm{S: st})
}

// Kode stasiun: AWLR-<LOKASI>-<NOMOR>, mis. AWLR-KDR-01. User MQTT alat = kode huruf kecil.
var (
	codeRe = regexp.MustCompile(`^AWLR-([A-Z0-9]{2,12})-([0-9]{2,3})$`)
	lokRe  = regexp.MustCompile(`^[A-Z0-9]{2,12}$`)
)

// codeParts memecah kode menjadi lokasi dan nomor; kosong bila kode lama tidak sesuai format.
func codeParts(code string) (lok, no string) {
	if m := codeRe.FindStringSubmatch(code); m != nil {
		return m[1], m[2]
	}
	return "", ""
}

// readStationForm membaca dan memvalidasi isian form stasiun.
// formReader membaca isian form dan mengumpulkan pesan kesalahan per kolom.
type formReader struct {
	r    *http.Request
	errs map[string]string
}

func newFormReader(r *http.Request) *formReader { return &formReader{r: r, errs: map[string]string{}} }

func (f *formReader) str(k string) string { return strings.TrimSpace(f.r.PostFormValue(k)) }

func (f *formReader) on(k string) bool { return f.r.PostFormValue(k) == "1" }

// optNum: angka opsional (kosong = nil).
func (f *formReader) optNum(k, label string) *float64 {
	v := f.str(k)
	if v == "" {
		return nil
	}
	n, err := parseNum(v)
	if err != nil {
		f.errs[k] = label + " harus berupa angka."
		return nil
	}
	return &n
}

// reqNum: angka wajib dalam rentang min..max.
func (f *formReader) reqNum(k, label string, min, max float64) float64 {
	n, err := parseNum(f.str(k))
	if err != nil {
		f.errs[k] = label + " wajib diisi dengan angka."
		return 0
	}
	if n < min || n > max {
		f.errs[k] = label + " harus antara " + fmtNum(min, 0) + " dan " + fmtNum(max, 0) + "."
	}
	return n
}

// first: pesan kesalahan pertama menurut urutan kolom.
func (f *formReader) first(keys ...string) string {
	for _, k := range keys {
		if m := f.errs[k]; m != "" {
			return m
		}
	}
	return ""
}

func (s *Server) readStationForm(r *http.Request, st *store.Station, isNew bool) map[string]string {
	f := newFormReader(r)
	s.readStationInfo(f, st)
	if isNew && f.str("dry") == "1" {
		st.DryCalib, st.SensorHeight, st.LevelOffset = true, 0, 0
	} else if isNew {
		st.SensorHeight = f.reqNum("sensor_height", "Tinggi sensor ke dasar", 0, 1000)
		st.LevelOffset = 0
		if f.str("level_offset_cm") != "" {
			st.LevelOffset = f.reqNum("level_offset_cm", "Koreksi", -10000, 10000) / 100
		}
	}
	readThresholds(f, st)
	if st.Kind == store.KindGate {
		readGateRules(f, st)
	} else {
		st.AutoSPHigh, st.AutoSPLow, st.GateMin, st.GateMax = nil, nil, 0, 100
	}
	st.IsActive = f.on("is_active")
	return f.errs
}

// readStationInfo: kode, nama, jenis, lokasi, dan koordinat.
func (s *Server) readStationInfo(f *formReader, st *store.Station) {
	lok := strings.ToUpper(f.str("lokasi"))
	no, err := strconv.Atoi(f.str("nomor"))
	st.Code = fmt.Sprintf("AWLR-%s-%02d", lok, no)
	if !lokRe.MatchString(lok) {
		f.errs["code"] = "Lokasi 2-12 huruf atau angka, tanpa spasi (mis. KDR)."
	} else if err != nil || no < 1 || no > 999 {
		f.errs["code"] = "Nomor wajib diisi, 1 sampai 999."
	} else if exists, err := s.Store.CodeExists(f.r.Context(), st.Code, st.ID); err == nil && exists {
		f.errs["code"] = "Kode sudah dipakai stasiun lain."
	}
	st.Name = f.str("name")
	if st.Name == "" || len(st.Name) > 100 {
		f.errs["name"] = "Nama stasiun wajib diisi (maksimal 100 karakter)."
	}
	st.Kind = f.str("kind")
	if st.Kind != store.KindAWLR && st.Kind != store.KindGate {
		f.errs["kind"] = "Pilih jenis stasiun."
		st.Kind = store.KindAWLR
	}
	st.Location = f.str("location")
	if len(st.Location) > 200 {
		f.errs["location"] = "Keterangan lokasi maksimal 200 karakter."
	}
	if lat, lng, err := parseCoordInput(f.r.Context(), f.str("coord")); err != nil {
		f.errs["coord"] = err.Error()
	} else {
		st.Latitude, st.Longitude = lat, lng
	}
}

// readThresholds: batas Waspada < Siaga < Awas untuk peringatan.
func readThresholds(f *formReader, st *store.Station) {
	st.AlertEnabled = f.on("alert_enabled")
	st.WaspadaOn, st.SiagaOn, st.AwasOn = f.on("waspada_on"), f.on("siaga_on"), f.on("awas_on")
	st.WaspadaLevel = f.optNum("waspada_level", "Batas Waspada")
	st.SiagaLevel = f.optNum("siaga_level", "Batas Siaga")
	st.AwasLevel = f.optNum("awas_level", "Batas Awas")
	if !st.AlertEnabled {
		return
	}
	if !st.WaspadaOn && !st.SiagaOn && !st.AwasOn {
		f.errs["alert_enabled"] = "Aktifkan minimal satu tingkat, atau matikan batas siaga."
	}
	levels := []struct {
		on    bool
		v     *float64
		k     string
		label string
	}{{st.WaspadaOn, st.WaspadaLevel, "waspada_level", "Waspada"}, {st.SiagaOn, st.SiagaLevel, "siaga_level", "Siaga"}, {st.AwasOn, st.AwasLevel, "awas_level", "Awas"}}
	var prev *float64
	for _, l := range levels {
		switch {
		case !l.on || f.errs[l.k] != "":
		case l.v == nil:
			f.errs[l.k] = "Isi batas " + l.label + " atau matikan tingkat ini."
		default:
			if prev != nil && *l.v <= *prev {
				f.errs[l.k] = "Harus lebih tinggi dari tingkat sebelumnya (Waspada < Siaga < Awas)."
			}
			prev = l.v
		}
	}
}

// readGateRules: aturan buka-tutup otomatis dan batas bukaan pintu.
// Dipakai form stasiun dan form aturan di tab Pintu Air.
func readGateRules(f *formReader, st *store.Station) {
	st.AutoSPHigh = f.optNum("auto_sp_high", "Tinggi air untuk membuka")
	st.AutoSPLow = f.optNum("auto_sp_low", "Tinggi air untuk menutup")
	if f.errs["auto_sp_high"] == "" && f.errs["auto_sp_low"] == "" {
		if (st.AutoSPHigh == nil) != (st.AutoSPLow == nil) {
			f.errs["auto_sp_high"] = "Isi kedua tinggi air sekaligus, atau kosongkan keduanya."
		} else if st.AutoSPHigh != nil && *st.AutoSPLow >= *st.AutoSPHigh {
			f.errs["auto_sp_low"] = "Tinggi air untuk menutup harus lebih kecil dari tinggi air untuk membuka."
		}
	}
	st.GateMin = f.reqNum("gate_min", "Bukaan paling kecil", 0, 100)
	st.GateMax = f.reqNum("gate_max", "Bukaan paling besar", 0, 100)
	if f.errs["gate_min"] == "" && f.errs["gate_max"] == "" && st.GateMin >= st.GateMax {
		f.errs["gate_max"] = "Bukaan paling besar harus lebih dari bukaan paling kecil."
	}
}

func (s *Server) stationCreate(w http.ResponseWriter, r *http.Request) {
	st := &store.Station{}
	errs := s.readStationForm(r, st, true)
	if len(errs) > 0 {
		s.renderStationForm(w, r, http.StatusUnprocessableEntity, stationForm{S: st, IsNew: true, Errors: errs, Coord: r.PostFormValue("coord")})
		return
	}
	if err := s.Store.CreateStation(r.Context(), st); err != nil {
		s.serverError(w, r, err)
		return
	}
	if st.DryCalib {
		if err := s.Store.MarkDryCalib(r.Context(), st.ID); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	s.audit(r, "tambah_stasiun", "station", st.Code, map[string]any{"nama": st.Name, "jenis": st.Kind})
	s.Svc.Reevaluate(r.Context(), st.ID)
	if err := s.syncMQTT(r.Context(), st, ""); err != nil {
		s.Log.Error("akun MQTT", "err", err)
		redirectFlashErr(w, r, mqttBack, "Stasiun ditambahkan, tetapi akun MQTT gagal dibuat ("+err.Error()+"). Atur di sini.")
		return
	}
	msg := "Stasiun " + st.Name + " berhasil ditambahkan."
	if s.MQTTAcct != nil {
		msg += " User dan password MQTT alat ada di Pengaturan > Akun & Topik MQTT."
	}
	redirectFlash(w, r, "/stasiun", msg)
}

func (s *Server) stationUpdate(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	st, err := s.Store.StationByID(r.Context(), id)
	if s.notFound(w, r, err) {
		return
	}
	old := *st
	errs := s.readStationForm(r, st, false)
	if len(errs) > 0 {
		s.renderStationForm(w, r, http.StatusUnprocessableEntity, stationForm{S: st, Errors: errs, Coord: r.PostFormValue("coord")})
		return
	}
	if err := s.Store.UpdateStation(r.Context(), st); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ubah_stasiun", "station", st.Code, map[string]any{"kode_lama": old.Code, "nama": st.Name, "jenis": st.Kind, "aktif": st.IsActive})
	s.Svc.Reevaluate(r.Context(), st.ID)
	if old.Code != st.Code { // user dan topik akun alat ikut kode stasiun
		if err := s.syncMQTT(r.Context(), st, ""); err != nil {
			s.Log.Error("akun MQTT", "err", err)
			redirectFlashErr(w, r, mqttBack, "Stasiun tersimpan, tetapi topik akun MQTT gagal diperbarui ("+err.Error()+").")
			return
		}
	}
	msg := "Perubahan stasiun " + st.Name + " tersimpan."
	settingsChanged := !eqPtr(old.AutoSPHigh, st.AutoSPHigh) || !eqPtr(old.AutoSPLow, st.AutoSPLow) || old.GateMin != st.GateMin || old.GateMax != st.GateMax
	if st.IsGate() && settingsChanged {
		if err := s.Svc.PushSettings(st); err != nil {
			setFlash(w, "Data tersimpan, tetapi setpoint belum terkirim ke PLC ("+err.Error()+"). Simpan ulang saat stasiun online.", true)
			http.Redirect(w, r, "/stasiun", http.StatusSeeOther)
			return
		}
		msg += " Setpoint AUTO dikirim ke PLC, tunggu konfirmasi di tab Pintu Air."
	}
	redirectFlash(w, r, "/stasiun", msg)
}

func eqPtr(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (s *Server) stationDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	st, err := s.Store.StationByID(r.Context(), id)
	if s.notFound(w, r, err) {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(r.PostFormValue("confirm_code")), st.Code) {
		setFlash(w, "Kode konfirmasi tidak cocok. Stasiun tidak dihapus.", true)
		http.Redirect(w, r, "/stasiun/"+strconv.FormatInt(st.ID, 10), http.StatusSeeOther)
		return
	}
	mUser, _, _ := s.Store.StationMQTT(r.Context(), st.ID)
	if err := s.Store.DeleteStation(r.Context(), st.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.dropMQTT(r, mUser)
	s.audit(r, "hapus_stasiun", "station", st.Code, map[string]any{"nama": st.Name})
	s.Hub.Publish("station_removed", map[string]string{"code": st.Code})
	s.Svc.AlarmsChanged()
	redirectFlash(w, r, "/stasiun", "Stasiun "+st.Name+" beserta seluruh datanya sudah dihapus.")
}
