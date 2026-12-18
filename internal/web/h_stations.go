package web

import (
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
	S      *store.Station
	IsNew  bool
	Errors map[string]string
	Prefix string
	Coord  string // isian lokasi apa adanya, ditampilkan lagi bila ada kesalahan
}

func (s *Server) renderStationForm(w http.ResponseWriter, r *http.Request, status int, f stationForm) {
	if f.Errors == nil {
		f.Errors = map[string]string{}
	}
	f.Prefix = s.Svc.Runtime().TopicPrefix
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

var codeRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{1,31}$`)

// readStationForm membaca dan memvalidasi isian form stasiun.
func (s *Server) readStationForm(r *http.Request, st *store.Station, isNew bool) map[string]string {
	errs := map[string]string{}
	f := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	optNum := func(k, label string) *float64 {
		v := f(k)
		if v == "" {
			return nil
		}
		n, err := parseNum(v)
		if err != nil {
			errs[k] = label + " harus berupa angka."
			return nil
		}
		return &n
	}
	reqNum := func(k, label string, min, max float64) float64 {
		n, err := parseNum(f(k))
		if err != nil {
			errs[k] = label + " wajib diisi dengan angka."
			return 0
		}
		if n < min || n > max {
			errs[k] = label + " harus antara " + fmtNum(min, 0) + " dan " + fmtNum(max, 0) + "."
		}
		return n
	}
	st.Code = strings.ToUpper(f("code"))
	if !codeRe.MatchString(st.Code) {
		errs["code"] = "Kode 2-32 karakter: huruf, angka, tanda - atau _ (tanpa spasi)."
	} else if exists, err := s.Store.CodeExists(r.Context(), st.Code, st.ID); err == nil && exists {
		errs["code"] = "Kode sudah dipakai stasiun lain."
	}
	st.Name = f("name")
	if st.Name == "" || len(st.Name) > 100 {
		errs["name"] = "Nama stasiun wajib diisi (maksimal 100 karakter)."
	}
	st.Kind = f("kind")
	if st.Kind != store.KindAWLR && st.Kind != store.KindGate {
		errs["kind"] = "Pilih jenis stasiun."
		st.Kind = store.KindAWLR
	}
	st.Location = f("location")
	if len(st.Location) > 200 {
		errs["location"] = "Keterangan lokasi maksimal 200 karakter."
	}
	if lat, lng, err := parseCoordInput(r.Context(), f("coord")); err != nil {
		errs["coord"] = err.Error()
	} else {
		st.Latitude, st.Longitude = lat, lng
	}
	if isNew {
		st.SensorHeight = reqNum("sensor_height", "Tinggi sensor ke dasar", 0, 1000)
		if v := f("level_offset_cm"); v != "" {
			st.LevelOffset = reqNum("level_offset_cm", "Koreksi", -10000, 10000) / 100
		} else {
			st.LevelOffset = 0
		}
	}
	st.AlertEnabled = r.PostFormValue("alert_enabled") == "1"
	st.WaspadaOn = r.PostFormValue("waspada_on") == "1"
	st.SiagaOn = r.PostFormValue("siaga_on") == "1"
	st.AwasOn = r.PostFormValue("awas_on") == "1"
	st.WaspadaLevel = optNum("waspada_level", "Batas Waspada")
	st.SiagaLevel = optNum("siaga_level", "Batas Siaga")
	st.AwasLevel = optNum("awas_level", "Batas Awas")
	if st.AlertEnabled {
		check := func(on bool, v *float64, k, label string) {
			if on && v == nil && errs[k] == "" {
				errs[k] = "Isi batas " + label + " atau matikan tingkat ini."
			}
		}
		check(st.WaspadaOn, st.WaspadaLevel, "waspada_level", "Waspada")
		check(st.SiagaOn, st.SiagaLevel, "siaga_level", "Siaga")
		check(st.AwasOn, st.AwasLevel, "awas_level", "Awas")
		if !st.WaspadaOn && !st.SiagaOn && !st.AwasOn {
			errs["alert_enabled"] = "Aktifkan minimal satu tingkat, atau matikan batas siaga."
		}
		order := []struct {
			on bool
			v  *float64
			k  string
		}{{st.WaspadaOn, st.WaspadaLevel, "waspada_level"}, {st.SiagaOn, st.SiagaLevel, "siaga_level"}, {st.AwasOn, st.AwasLevel, "awas_level"}}
		var prev *float64
		for _, o := range order {
			if o.on && o.v != nil {
				if prev != nil && *o.v <= *prev && errs[o.k] == "" {
					errs[o.k] = "Harus lebih tinggi dari tingkat sebelumnya (Waspada < Siaga < Awas)."
				}
				prev = o.v
			}
		}
	}
	if st.Kind == store.KindGate {
		st.AutoSPHigh = optNum("auto_sp_high", "Batas atas AUTO")
		st.AutoSPLow = optNum("auto_sp_low", "Batas bawah AUTO")
		if (st.AutoSPHigh == nil) != (st.AutoSPLow == nil) {
			errs["auto_sp_high"] = "Isi batas atas dan bawah sekaligus, atau kosongkan keduanya."
		} else if st.AutoSPHigh != nil && *st.AutoSPLow >= *st.AutoSPHigh {
			errs["auto_sp_low"] = "Batas bawah harus lebih kecil dari batas atas."
		}
		st.GateMin = reqNum("gate_min", "Bukaan minimum", 0, 100)
		st.GateMax = reqNum("gate_max", "Bukaan maksimum", 0, 100)
		if errs["gate_min"] == "" && errs["gate_max"] == "" && st.GateMin >= st.GateMax {
			errs["gate_max"] = "Bukaan maksimum harus lebih besar dari minimum."
		}
	} else {
		st.AutoSPHigh, st.AutoSPLow, st.GateMin, st.GateMax = nil, nil, 0, 100
	}
	st.IsActive = r.PostFormValue("is_active") == "1"
	return errs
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
	s.audit(r, "tambah_stasiun", "station", st.Code, map[string]any{"nama": st.Name, "jenis": st.Kind})
	s.Svc.Reevaluate(r.Context(), st.ID)
	redirectFlash(w, r, "/stasiun", "Stasiun "+st.Name+" berhasil ditambahkan.")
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
	if err := s.Store.DeleteStation(r.Context(), st.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "hapus_stasiun", "station", st.Code, map[string]any{"nama": st.Name})
	s.Hub.Publish("station_removed", map[string]string{"code": st.Code})
	s.Svc.AlarmsChanged()
	redirectFlash(w, r, "/stasiun", "Stasiun "+st.Name+" beserta seluruh datanya sudah dihapus.")
}
