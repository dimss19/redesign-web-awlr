// Package core berisi logika inti: jembatan MQTT, mesin alarm, dan perintah pintu.
package core

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"awlr/internal/hub"
	"awlr/internal/store"
)

// Runtime adalah pengaturan yang bisa diubah Administrator dari halaman Pengaturan.
type Runtime struct {
	MQTTURL      string
	MQTTUsername string
	MQTTPassword string
	TopicPrefix  string
	StaleSeconds int
}

const (
	KeyMQTTURL      = "mqtt_url"
	KeyMQTTUsername = "mqtt_username"
	KeyMQTTPassword = "mqtt_password"
	KeyTopicPrefix  = "mqtt_prefix"
	KeyStaleSeconds = "stale_seconds"

	CommandTimeout = 15 * time.Second
)

type Service struct {
	Store *store.Store
	Hub   *hub.Hub
	Log   *slog.Logger

	mu      sync.RWMutex
	alarmMu sync.Mutex // satu evaluasi alarm pada satu waktu agar tidak terbuka ganda
	rt      Runtime
	bridge  *bridge
	lastCmd map[string]time.Time // kunci: stationID:userID
	online  map[int64]bool
}

func NewService(st *store.Store, h *hub.Hub, log *slog.Logger, defaults Runtime) (*Service, error) {
	s := &Service{Store: st, Hub: h, Log: log, lastCmd: map[string]time.Time{}, online: map[int64]bool{}}
	cfg, err := st.GetConfig(context.Background())
	if err != nil {
		return nil, err
	}
	rt := defaults
	if v, ok := cfg[KeyMQTTURL]; ok {
		rt.MQTTURL = v
	}
	if v, ok := cfg[KeyMQTTUsername]; ok {
		rt.MQTTUsername = v
	}
	if v, ok := cfg[KeyMQTTPassword]; ok {
		rt.MQTTPassword = v
	}
	if v, ok := cfg[KeyTopicPrefix]; ok && v != "" {
		rt.TopicPrefix = v
	}
	if v, err := strconv.Atoi(cfg[KeyStaleSeconds]); err == nil && v >= 10 {
		rt.StaleSeconds = v
	}
	if rt.TopicPrefix == "" {
		rt.TopicPrefix = "awlr/v1"
	}
	if rt.StaleSeconds < 10 {
		rt.StaleSeconds = 60
	}
	s.rt = rt
	return s, nil
}

func (s *Service) Runtime() Runtime {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rt
}

func (s *Service) StaleSeconds() int { return s.Runtime().StaleSeconds }

// Start menjalankan koneksi MQTT dan pekerja latar (cek offline, timeout perintah).
func (s *Service) Start(ctx context.Context) {
	s.connect()
	go s.loop(ctx)
}

// ApplyRuntime menyimpan pengaturan baru lalu menyambung ulang MQTT bila perlu.
func (s *Service) ApplyRuntime(ctx context.Context, rt Runtime) error {
	if err := s.Store.SetConfig(ctx, map[string]string{
		KeyMQTTURL: rt.MQTTURL, KeyMQTTUsername: rt.MQTTUsername, KeyMQTTPassword: rt.MQTTPassword,
		KeyTopicPrefix: rt.TopicPrefix, KeyStaleSeconds: strconv.Itoa(rt.StaleSeconds),
	}); err != nil {
		return err
	}
	s.mu.Lock()
	old := s.rt
	s.rt = rt
	s.mu.Unlock()
	if old.MQTTURL != rt.MQTTURL || old.MQTTUsername != rt.MQTTUsername || old.MQTTPassword != rt.MQTTPassword || old.TopicPrefix != rt.TopicPrefix {
		s.connect()
	}
	return nil
}

func (s *Service) Stop() {
	s.mu.Lock()
	b := s.bridge
	s.bridge = nil
	s.mu.Unlock()
	if b != nil {
		b.close()
	}
}

func (s *Service) loop(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	purge := time.NewTicker(time.Hour)
	defer purge.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.checkOffline(ctx)
			s.checkCommandTimeouts(ctx)
		case <-purge.C:
			_ = s.Store.PurgeExpiredSessions(ctx)
		}
	}
}

// PublishStation mengirim snapshot terbaru satu stasiun ke semua browser.
func (s *Service) PublishStation(ctx context.Context, stationID int64) {
	st, err := s.Store.StationByID(ctx, stationID)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.online[st.ID] = st.Live.IsOnline(time.Now(), s.rt.StaleSeconds)
	s.mu.Unlock()
	s.Hub.Publish("station", s.View(st))
}

// ---- Status online / offline ----

func (s *Service) checkOffline(ctx context.Context) {
	stations, err := s.Store.ListStations(ctx, true)
	if err != nil {
		return
	}
	now := time.Now()
	stale := s.StaleSeconds()
	for _, st := range stations {
		on := st.Live.IsOnline(now, stale)
		s.mu.Lock()
		prev, known := s.online[st.ID]
		s.online[st.ID] = on
		s.mu.Unlock()
		if known && prev != on {
			s.Hub.Publish("station", s.View(st))
		}
		s.reconcileOffline(ctx, st, on)
	}
}

// reconcileOffline memastikan alarm offline sesuai status terkini.
func (s *Service) reconcileOffline(ctx context.Context, st *store.Station, online bool) {
	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()
	active, _ := s.Store.ActiveAlarm(ctx, st.ID, "offline", "")
	switch {
	case !online && st.Live.LastSeen != nil && active == nil:
		a := &store.Alarm{StationID: st.ID, Kind: "offline", Code: "OFFLINE", Severity: "kritis",
			Message: "Stasiun offline: tidak ada data masuk atau koneksi perangkat terputus"}
		if err := s.Store.OpenAlarm(ctx, a); err == nil {
			s.alarmChanged()
		}
	case online && active != nil:
		if err := s.Store.ClearAlarm(ctx, active.ID); err == nil {
			s.alarmChanged()
		}
	}
}

// AlarmsChanged menyiarkan jumlah alarm aktif terbaru.
func (s *Service) AlarmsChanged() { s.alarmChanged() }

func (s *Service) alarmChanged() {
	n, err := s.Store.CountActiveAlarms(context.Background())
	if err == nil {
		s.Hub.Publish("alarms", map[string]int{"active": n})
	}
}

// EvaluateLevel membuka/menutup alarm siaga elevasi sesuai batas stasiun.
func (s *Service) EvaluateLevel(ctx context.Context, st *store.Station, elevation *float64) {
	level := ""
	if elevation != nil {
		level = st.AlertLevel(*elevation)
	}
	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()
	active, _ := s.Store.ActiveAlarm(ctx, st.ID, "level", "")
	if active != nil && active.Code == level {
		return
	}
	changed := false
	if active != nil {
		if s.Store.ClearAlarm(ctx, active.ID) == nil {
			changed = true
		}
	}
	if level != "" {
		var thr float64
		for _, t := range st.Thresholds() {
			if t.Level == level {
				thr = t.Value
			}
		}
		a := &store.Alarm{StationID: st.ID, Kind: "level", Code: level, Severity: level, Value: elevation,
			Message: fmt.Sprintf("Elevasi muka air mencapai batas %s (%s m)", store.AlertLabel(level), fmtNum(thr, 2))}
		if s.Store.OpenAlarm(ctx, a) == nil {
			changed = true
		}
	}
	if changed {
		s.alarmChanged()
	}
}

// Reevaluate dipanggil setelah stasiun/kalibrasi diubah.
func (s *Service) Reevaluate(ctx context.Context, stationID int64) {
	st, err := s.Store.StationByID(ctx, stationID)
	if err != nil {
		return
	}
	if !st.IsActive {
		_ = s.Store.ClearStationAlarms(ctx, st.ID, "level")
		_ = s.Store.ClearStationAlarms(ctx, st.ID, "offline")
		s.alarmChanged()
		return
	}
	s.EvaluateLevel(ctx, st, st.Live.Elevation)
	s.Hub.Publish("station", s.View(st))
}

// ---- Perintah pintu ----

type CommandError struct{ Msg string }

func (e *CommandError) Error() string { return e.Msg }

func reject(msg string) error { return &CommandError{msg} }

var validCommands = map[string]bool{"OPEN": true, "CLOSE": true, "STOP": true, "SET_POSITION": true, "SET_MODE": true}

// SendCommand memvalidasi lalu mengirim perintah pintu ke PLC lewat MQTT.
func (s *Service) SendCommand(ctx context.Context, user *store.User, st *store.Station, cmd, value string) (*store.Command, error) {
	cmd = strings.ToUpper(strings.TrimSpace(cmd))
	if !validCommands[cmd] {
		return nil, reject("Perintah tidak dikenal.")
	}
	if !st.IsGate() {
		return nil, reject("Stasiun ini tidak memiliki pintu air.")
	}
	if !st.Live.IsOnline(time.Now(), s.StaleSeconds()) {
		return nil, reject("Stasiun sedang offline, perintah tidak dapat dikirim.")
	}
	if !s.MQTTConnected() {
		return nil, reject("Server belum terhubung ke broker MQTT.")
	}
	mode := ""
	if st.Live.GateMode != nil {
		mode = *st.Live.GateMode
	}
	var val *string
	switch cmd {
	case "SET_MODE":
		value = strings.ToUpper(value)
		if value != "AUTO" && value != "REMOTE" {
			return nil, reject("Pilih Otomatis atau Dari web.")
		}
		if mode == "LOCAL" {
			return nil, reject("Pintu sedang diatur dari panel di lapangan. Ubah dari panel tersebut.")
		}
		if mode == value {
			return nil, reject("Pintu sudah diatur " + modeLabel(value) + ".")
		}
		val = &value
	case "OPEN", "CLOSE", "SET_POSITION":
		if mode != "REMOTE" {
			return nil, reject("Pilih \"Dari web\" terlebih dahulu untuk menggerakkan pintu dari halaman ini.")
		}
		if st.Live.InterlockOK != nil && !*st.Live.InterlockOK {
			code := 0
			if st.Live.InterlockCode != nil {
				code = *st.Live.InterlockCode
			}
			return nil, reject("Alat di lapangan belum siap: " + InterlockReason(code) + ".")
		}
		if cmd == "SET_POSITION" {
			f, err := strconv.ParseFloat(strings.ReplaceAll(value, ",", "."), 64)
			if err != nil {
				return nil, reject("Bukaan harus berupa angka.")
			}
			if f < st.GateMin || f > st.GateMax {
				return nil, reject(fmt.Sprintf("Bukaan harus antara %s%% dan %s%%.", fmtNum(st.GateMin, 0), fmtNum(st.GateMax, 0)))
			}
			v := strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64)
			val = &v
		}
	}
	// Batasi 1 perintah per 2 detik per stasiun per user (STOP selalu boleh).
	key := strconv.FormatInt(st.ID, 10) + ":" + strconv.FormatInt(user.ID, 10)
	s.mu.Lock()
	if cmd != "STOP" && time.Since(s.lastCmd[key]) < 2*time.Second {
		s.mu.Unlock()
		return nil, reject("Tunggu 2 detik sebelum mengirim perintah berikutnya.")
	}
	s.lastCmd[key] = time.Now()
	s.mu.Unlock()

	if cmd != "STOP" {
		if last, err := s.Store.ListCommands(ctx, st.ID, 1); err == nil && len(last) == 1 {
			running := last[0].Status == "SENT" || (last[0].Status == "ACCEPTED" && time.Since(last[0].UpdatedAt) < 3*time.Minute)
			if running && last[0].Command != "SET_MODE" {
				return nil, reject("Perintah sebelumnya masih berjalan. Tunggu selesai atau tekan STOP.")
			}
		}
	}
	seq, err := s.Store.NextCommandSeq(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	c := &store.Command{ID: newUUID(), StationID: st.ID, UserName: user.Name, Command: cmd, Value: val, Seq: seq, Status: "SENT"}
	if err := s.Store.CreateCommand(ctx, c, user.ID); err != nil {
		return nil, err
	}
	payload := map[string]any{"cmd_id": c.ID, "seq": seq, "cmd": cmd, "user": user.Username, "ts": time.Now().Unix(), "ttl": 30}
	if val != nil {
		if cmd == "SET_POSITION" {
			f, _ := strconv.ParseFloat(*val, 64)
			payload["value"] = f
		} else {
			payload["value"] = *val
		}
	}
	if err := s.publish(st.Code, "cmd", payload); err != nil {
		code := -1
		failed, _ := s.Store.UpdateCommandStatus(ctx, c.ID, "FAILED", &code)
		if failed != nil {
			s.publishCommand(*failed)
		}
		return nil, reject("Gagal mengirim ke broker MQTT: " + err.Error())
	}
	c.CreatedAt = time.Now()
	s.publishCommand(*c)
	return c, nil
}

// PushSettings mengirim setpoint AUTO ke PLC (bila stasiun pintu dan broker terhubung).
func (s *Service) PushSettings(st *store.Station) error {
	if !st.IsGate() {
		return nil
	}
	d := desired(st)
	return s.publish(st.Code, "settings/set", map[string]any{
		"rev": time.Now().Unix(), "sp_hi": d.SPHigh, "sp_lo": d.SPLow, "gp_min": d.GPMin, "gp_max": d.GPMax,
	})
}

func (s *Service) checkCommandTimeouts(ctx context.Context) {
	cmds, err := s.Store.TimeoutCommands(ctx, CommandTimeout)
	if err != nil {
		return
	}
	for _, c := range cmds {
		s.publishCommand(c)
	}
}

// CommandView adalah data perintah untuk browser.
type CommandView struct {
	ID          string    `json:"id"`
	Station     string    `json:"station"`
	Command     string    `json:"command"`
	Label       string    `json:"label"`
	Status      string    `json:"status"`
	StatusLabel string    `json:"statusLabel"`
	Reason      string    `json:"reason"`
	User        string    `json:"user"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (s *Service) CommandView(c store.Command, stationCode string) CommandView {
	v := CommandView{ID: c.ID, Station: stationCode, Command: c.Command, Label: CommandLabel(c.Command, c.Value),
		Status: c.Status, StatusLabel: CommandStatusLabel(c.Status), User: c.UserName, CreatedAt: c.CreatedAt}
	if c.ResultCode != nil && *c.ResultCode > 0 && (c.Status == "REJECTED" || c.Status == "FAILED") {
		v.Reason = InterlockReason(*c.ResultCode)
	}
	if c.Status == "TIMEOUT" {
		v.Reason = "PLC tidak membalas dalam " + strconv.Itoa(int(CommandTimeout.Seconds())) + " detik"
	}
	return v
}

func (s *Service) publishCommand(c store.Command) {
	code := ""
	if st, err := s.Store.StationByID(context.Background(), c.StationID); err == nil {
		code = st.Code
	}
	s.Hub.Publish("command", s.CommandView(c, code))
}

func CommandLabel(cmd string, val *string) string {
	v := ""
	if val != nil {
		v = *val
	}
	switch cmd {
	case "OPEN":
		return "Buka pintu"
	case "CLOSE":
		return "Tutup pintu"
	case "STOP":
		return "Hentikan pintu"
	case "SET_POSITION":
		return "Atur bukaan ke " + strings.Replace(v, ".", ",", 1) + "%"
	case "SET_MODE":
		return "Ganti ke " + modeLabel(v)
	}
	return cmd
}

func CommandStatusLabel(st string) string {
	switch st {
	case "SENT":
		return "Terkirim, menunggu alat"
	case "ACCEPTED":
		return "Diterima alat, sedang berjalan"
	case "DONE":
		return "Selesai"
	case "REJECTED":
		return "Ditolak alat"
	case "FAILED":
		return "Gagal"
	case "TIMEOUT":
		return "Tidak ada balasan"
	case "STOPPED":
		return "Dihentikan"
	}
	return st
}

// modeLabel: nama mode pintu dalam bahasa sehari-hari.
func modeLabel(m string) string {
	switch m {
	case "AUTO":
		return "Otomatis"
	case "REMOTE":
		return "Dari web"
	case "LOCAL":
		return "Dari panel lapangan"
	}
	return m
}

func fmtNum(f float64, dec int) string {
	s := strconv.FormatFloat(f, 'f', dec, 64)
	return strings.Replace(s, ".", ",", 1)
}
