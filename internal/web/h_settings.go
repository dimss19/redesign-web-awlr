package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"awlr/internal/backup"
	"awlr/internal/core"
	"awlr/internal/store"
)

// ---- Pengaturan sistem ----

type settingsData struct {
	RT        core.Runtime
	Connected bool
	Errors    map[string]string
	HasPass   bool
	Report    ReportCfg
	OwnName   string // nama instansi milik operator (kosong = bawaan)
	Section   string // identitas | laporan | koneksi | perangkat | backup
	Backups   []backup.File
	BackupErr string
	IsAdmin   bool
	Stations  []*store.Station // pilihan stasiun untuk pratinjau laporan
	Columns   []struct{ Key, Label string }
	Accents   []struct{ Key, Label string }
	Intervals []struct {
		Key, Label string
		D          time.Duration
	}
}

// settingsSection: operator hanya punya bagian Identitas dan Laporan.
func settingsSection(r *http.Request) string {
	b := r.URL.Query().Get("bagian")
	if !currentUser(r).IsAdmin() {
		if b == "identitas" {
			return b
		}
		return "laporan"
	}
	switch b {
	case "laporan", "koneksi", "perangkat", "backup":
		return b
	case "unduhan":
		return "laporan"
	default:
		return "identitas"
	}
}

func (s *Server) settingsView(r *http.Request, section string, errs map[string]string, rt core.Runtime) settingsData {
	stations, _ := s.visibleStations(r)
	own := ""
	if u := currentUser(r); !u.IsAdmin() {
		if ub, err := s.Store.GetUserBrand(r.Context(), u.ID); err == nil {
			own = ub.OrgName
		}
	}
	var backups []backup.File
	backupErr := ""
	if section == "backup" {
		var err error
		if backups, err = backup.List(s.BackupDir); err != nil {
			backupErr = err.Error()
		}
	}
	return settingsData{Backups: backups, BackupErr: backupErr, OwnName: own, RT: rt, Connected: s.Svc.MQTTConnected(), Errors: errs, HasPass: rt.MQTTPassword != "",
		Report: s.reportFor(r), Section: section, IsAdmin: currentUser(r).IsAdmin(), Stations: stations,
		Columns: exportColumns, Accents: reportAccents, Intervals: reportIntervals}
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "settings.html", Page{Title: "Pengaturan", Active: "pengaturan",
		Data: s.settingsView(r, settingsSection(r), map[string]string{}, s.Svc.Runtime())})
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
			Data:       s.settingsView(r, "koneksi", errs, rt)})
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
