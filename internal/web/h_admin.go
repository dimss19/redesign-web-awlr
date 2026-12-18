package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"awlr/internal/auth"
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

// ---- Pengguna ----

func (s *Server) userList(w http.ResponseWriter, r *http.Request) {
	users, err := s.Store.ListUsers(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	counts, _ := s.Store.UserStationCounts(r.Context())
	s.render(w, r, http.StatusOK, "users.html", Page{Title: "Pengguna", Active: "pengguna",
		Data: map[string]any{"Users": users, "Counts": counts}})
}

type userForm struct {
	U        *store.User
	IsNew    bool
	IsSelf   bool
	Errors   map[string]string
	Stations []*store.Station
	Selected map[int64]bool

	Brand       Brand // pratinjau logo
	OrgName     string
	HasLogo     bool
	DefaultName string
}

// formStations membaca centang stasiun dari form pengguna.
func formStations(r *http.Request) []int64 {
	var ids []int64
	for _, v := range r.PostForm["stations"] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

func idSet(ids []int64) map[int64]bool {
	m := map[int64]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func (s *Server) renderUserForm(w http.ResponseWriter, r *http.Request, status int, f userForm) {
	if f.Errors == nil {
		f.Errors = map[string]string{}
	}
	f.Stations, _ = s.Store.ListStations(r.Context(), false)
	if f.Selected == nil {
		f.Selected = map[int64]bool{}
		if !f.IsNew && f.U != nil {
			f.Selected, _ = s.Store.UserStationIDs(r.Context(), f.U.ID)
		}
	}
	def := s.Brand(r.Context())
	f.DefaultName = def.Name
	if f.Brand.Name == "" {
		f.Brand = def
		if !f.IsNew && f.U != nil {
			if ub, err := s.Store.GetUserBrand(r.Context(), f.U.ID); err == nil {
				f.OrgName, f.HasLogo = ub.OrgName, len(ub.Logo) > 0
				f.Brand = s.brandOfUser(r.Context(), f.U.ID)
				if ub.LogoMode == "color" {
					f.Brand.LogoMode = "color"
				}
			}
		}
	}
	title := "Ubah Pengguna"
	if f.IsNew {
		title = "Tambah Pengguna"
	}
	p := Page{Title: title, Active: "pengguna", Data: f}
	if len(f.Errors) > 0 {
		p.FlashError = "Periksa kembali isian yang ditandai merah."
	}
	s.render(w, r, status, "user_form.html", p)
}

// saveUserBrand menyimpan logo & nama instansi operator dari form pengguna.
func (s *Server) saveUserBrand(r *http.Request, userID int64, logo []byte, ct string) error {
	mode := "mono"
	if r.PostFormValue("brand_logo_mode") == "color" {
		mode = "color"
	}
	org := strings.TrimSpace(r.PostFormValue("org_name"))
	err := s.Store.SetUserBrand(r.Context(), userID, org, mode, logo, ct, r.PostFormValue("brand_logo_reset") == "1")
	s.forgetUserBrand(userID)
	return err
}

// readUserBrandForm memeriksa isian logo; pesan error masuk ke errs.
func readUserBrandForm(r *http.Request, errs map[string]string) ([]byte, string) {
	if len(strings.TrimSpace(r.PostFormValue("org_name"))) > 60 {
		errs["org_name"] = "Maksimal 60 karakter."
	}
	logo, ct, msg := readLogo(r, "brand_logo")
	if msg != "" {
		errs["brand_logo"] = msg
	}
	return logo, ct
}

func (s *Server) userNew(w http.ResponseWriter, r *http.Request) {
	s.renderUserForm(w, r, http.StatusOK, userForm{U: &store.User{Role: store.RoleOperator, IsActive: true}, IsNew: true})
}

func (s *Server) userEdit(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	u, err := s.Store.UserByID(r.Context(), id)
	if s.notFound(w, r, err) {
		return
	}
	s.renderUserForm(w, r, http.StatusOK, userForm{U: u, IsSelf: u.ID == currentUser(r).ID})
}

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,32}$`)

func (s *Server) userCreate(w http.ResponseWriter, r *http.Request) {
	u := &store.User{IsActive: true}
	errs := map[string]string{}
	u.Username = strings.TrimSpace(r.PostFormValue("username"))
	u.Name = strings.TrimSpace(r.PostFormValue("name"))
	u.Role = r.PostFormValue("role")
	if !usernameRe.MatchString(u.Username) {
		errs["username"] = "3-32 karakter: huruf, angka, titik, - atau _."
	} else if _, err := s.Store.UserByUsername(r.Context(), u.Username); err == nil {
		errs["username"] = "Nama pengguna sudah dipakai."
	}
	if u.Name == "" || len(u.Name) > 100 {
		errs["name"] = "Nama lengkap wajib diisi."
	}
	if u.Role != store.RoleAdmin && u.Role != store.RoleOperator {
		errs["role"] = "Pilih peran."
		u.Role = store.RoleOperator
	}
	pw := r.PostFormValue("password")
	if err := auth.ValidatePassword(pw); err != nil {
		errs["password"] = err.Error()
	}
	logo, logoCT := readUserBrandForm(r, errs)
	if len(errs) > 0 {
		s.renderUserForm(w, r, http.StatusUnprocessableEntity, userForm{U: u, IsNew: true, Errors: errs, Selected: idSet(formStations(r)), OrgName: strings.TrimSpace(r.PostFormValue("org_name"))})
		return
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	u.PasswordHash = hash
	if err := s.Store.CreateUser(r.Context(), u); err != nil {
		s.serverError(w, r, err)
		return
	}
	stations := formStations(r)
	if u.Role == store.RoleAdmin {
		stations = nil
	}
	if err := s.Store.SetUserStations(r.Context(), u.ID, stations); err != nil {
		s.serverError(w, r, err)
		return
	}
	if u.Role == store.RoleOperator && (logo != nil || strings.TrimSpace(r.PostFormValue("org_name")) != "") {
		if err := s.saveUserBrand(r, u.ID, logo, logoCT); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	s.audit(r, "tambah_pengguna", "user", u.Username, map[string]any{"peran": u.Role, "jumlah_stasiun": len(stations)})
	redirectFlash(w, r, "/pengguna", "Pengguna "+u.Name+" berhasil ditambahkan.")
}

func (s *Server) userUpdate(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	u, err := s.Store.UserByID(r.Context(), id)
	if s.notFound(w, r, err) {
		return
	}
	self := u.ID == currentUser(r).ID
	errs := map[string]string{}
	wasActiveAdmin := u.Role == store.RoleAdmin && u.IsActive
	u.Name = strings.TrimSpace(r.PostFormValue("name"))
	if u.Name == "" || len(u.Name) > 100 {
		errs["name"] = "Nama lengkap wajib diisi."
	}
	if !self {
		role := r.PostFormValue("role")
		if role == store.RoleAdmin || role == store.RoleOperator {
			u.Role = role
		}
		u.IsActive = r.PostFormValue("is_active") == "1"
	}
	if wasActiveAdmin && (u.Role != store.RoleAdmin || !u.IsActive) {
		if n, _ := s.Store.CountActiveAdmins(r.Context()); n <= 1 {
			errs["role"] = "Harus ada minimal satu Administrator aktif."
		}
	}
	pw := r.PostFormValue("password")
	if pw != "" {
		if err := auth.ValidatePassword(pw); err != nil {
			errs["password"] = err.Error()
		}
	}
	logo, logoCT := readUserBrandForm(r, errs)
	if len(errs) > 0 {
		s.renderUserForm(w, r, http.StatusUnprocessableEntity, userForm{U: u, IsSelf: self, Errors: errs, Selected: idSet(formStations(r))})
		return
	}
	if err := s.Store.UpdateUser(r.Context(), u); err != nil {
		s.serverError(w, r, err)
		return
	}
	stations := formStations(r)
	if u.Role == store.RoleAdmin {
		stations = nil
	}
	if err := s.Store.SetUserStations(r.Context(), u.ID, stations); err != nil {
		s.serverError(w, r, err)
		return
	}
	detail := map[string]any{"peran": u.Role, "aktif": u.IsActive, "reset_password": pw != "", "jumlah_stasiun": len(stations)}
	if u.Role == store.RoleOperator {
		if err := s.saveUserBrand(r, u.ID, logo, logoCT); err != nil {
			s.serverError(w, r, err)
			return
		}
		if logo != nil {
			detail["logo"] = "diganti"
		} else if r.PostFormValue("brand_logo_reset") == "1" {
			detail["logo"] = "dihapus"
		}
	}
	if pw != "" {
		hash, err := auth.HashPassword(pw)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		if err := s.Store.SetPassword(r.Context(), u.ID, hash); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	if !u.IsActive || pw != "" {
		keep := ""
		if self {
			keep, _ = r.Context().Value(keySessionHash).(string)
		}
		_ = s.Store.DeleteUserSessions(r.Context(), u.ID, keep)
	}
	s.audit(r, "ubah_pengguna", "user", u.Username, detail)
	redirectFlash(w, r, "/pengguna", "Perubahan pengguna "+u.Name+" tersimpan.")
}

// ---- Pengaturan sistem ----

type settingsData struct {
	RT        core.Runtime
	Connected bool
	Errors    map[string]string
	HasPass   bool
	Export    ExportCfg
	Columns   []struct{ Key, Label string }
	Section   string // identitas | unduhan | koneksi | perangkat
}

func settingsSection(r *http.Request) string {
	switch r.URL.Query().Get("bagian") {
	case "unduhan", "koneksi", "perangkat":
		return r.URL.Query().Get("bagian")
	default:
		return "identitas"
	}
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	rt := s.Svc.Runtime()
	s.render(w, r, http.StatusOK, "settings.html", Page{Title: "Pengaturan", Active: "pengaturan",
		Data: settingsData{RT: rt, Connected: s.Svc.MQTTConnected(), Errors: map[string]string{}, HasPass: rt.MQTTPassword != "",
			Export: s.ExportCfg(r.Context()), Columns: exportColumns, Section: settingsSection(r)}})
}

func (s *Server) settingsSubmit(w http.ResponseWriter, r *http.Request) {
	old := s.Svc.Runtime()
	rt := core.Runtime{
		MQTTURL:      strings.TrimSpace(r.PostFormValue("mqtt_url")),
		MQTTUsername: strings.TrimSpace(r.PostFormValue("mqtt_username")),
		MQTTPassword: r.PostFormValue("mqtt_password"),
		TopicPrefix:  strings.Trim(strings.TrimSpace(r.PostFormValue("mqtt_prefix")), "/"),
	}
	if r.PostFormValue("mqtt_password_keep") == "1" && rt.MQTTPassword == "" {
		rt.MQTTPassword = old.MQTTPassword
	}
	errs := map[string]string{}
	if u, err := url.Parse(rt.MQTTURL); err != nil || u.Host == "" || !validScheme(u.Scheme) {
		errs["mqtt_url"] = "Format alamat: tcp://host:1883, ssl://host:8883, atau ws:// / wss://."
	}
	if rt.TopicPrefix == "" || strings.ContainsAny(rt.TopicPrefix, "+# ") {
		errs["mqtt_prefix"] = "Awalan topik wajib diisi dan tidak boleh berisi spasi, + atau #."
	}
	stale, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("stale_seconds")))
	if err != nil || stale < 10 || stale > 86400 {
		errs["stale_seconds"] = "Isi antara 10 dan 86.400 detik."
	}
	rt.StaleSeconds = stale
	if len(errs) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, "settings.html", Page{Title: "Pengaturan", Active: "pengaturan",
			FlashError: "Periksa kembali isian yang ditandai merah.",
			Data: settingsData{RT: rt, Connected: s.Svc.MQTTConnected(), Errors: errs, HasPass: rt.MQTTPassword != "",
				Export: s.ExportCfg(r.Context()), Columns: exportColumns, Section: "koneksi"}})
		return
	}
	if err := s.Svc.ApplyRuntime(r.Context(), rt); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ubah_pengaturan", "config", "", map[string]any{"mqtt_url": rt.MQTTURL, "mqtt_username": rt.MQTTUsername,
		"mqtt_prefix": rt.TopicPrefix, "stale_seconds": rt.StaleSeconds, "password_diubah": rt.MQTTPassword != old.MQTTPassword})
	redirectFlash(w, r, "/pengaturan?bagian=koneksi", "Pengaturan tersimpan. Koneksi broker disambung ulang bila alamat atau akun berubah.")
}

func validScheme(s string) bool {
	switch s {
	case "tcp", "ssl", "tls", "mqtt", "mqtts", "ws", "wss":
		return true
	}
	return false
}

// ---- Log aktivitas ----

var actionLabels = map[string]string{
	"login": "Masuk", "login_gagal": "Gagal masuk", "ubah_password_sendiri": "Ubah password sendiri",
	"kalibrasi": "Kalibrasi sensor", "perintah_pintu": "Perintah pintu", "ekspor_riwayat": "Ekspor riwayat",
	"tambah_stasiun": "Tambah stasiun", "ubah_stasiun": "Ubah stasiun", "ubah_setpoint": "Ubah setpoint pintu", "hapus_stasiun": "Hapus stasiun",
	"tambah_pengguna": "Tambah pengguna", "ubah_pengguna": "Ubah pengguna", "ubah_pengaturan": "Ubah pengaturan",
	"ubah_identitas": "Ubah identitas & logo", "ubah_format_unduhan": "Ubah format unduhan",
}

type auditRow struct {
	store.AuditEntry
	Label string
}

func (s *Server) auditPage(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("hal"))
	if page < 1 {
		page = 1
	}
	per := 50
	entries, total, err := s.Store.ListAudit(r.Context(), per, (page-1)*per)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	rows := make([]auditRow, 0, len(entries))
	for _, e := range entries {
		l := actionLabels[e.Action]
		if l == "" {
			l = e.Action
		}
		rows = append(rows, auditRow{e, l})
	}
	s.render(w, r, http.StatusOK, "audit.html", Page{Title: "Log Aktivitas", Active: "log",
		Data: map[string]any{"Rows": rows, "Page": page, "Pages": (total + per - 1) / per, "Total": total}})
}
