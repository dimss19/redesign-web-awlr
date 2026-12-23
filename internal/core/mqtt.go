package core

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"awlr/internal/store"
)

type bridge struct {
	client mqtt.Client
	prefix string
}

func (b *bridge) close() { b.client.Disconnect(500) }

// MQTTConnected melaporkan apakah server sedang terhubung ke broker.
func (s *Service) MQTTConnected() bool {
	s.mu.RLock()
	b := s.bridge
	s.mu.RUnlock()
	return b != nil && b.client.IsConnectionOpen()
}

func (s *Service) connect() {
	s.Stop()
	rt := s.Runtime()
	if strings.TrimSpace(rt.MQTTURL) == "" {
		s.Log.Warn("alamat broker MQTT kosong, data perangkat tidak akan diterima")
		return
	}
	prefix := strings.Trim(rt.TopicPrefix, "/")
	opts := mqtt.NewClientOptions().
		AddBroker(rt.MQTTURL).
		SetClientID("awlr-server-" + randHex(4)).
		SetUsername(rt.MQTTUsername).
		SetPassword(rt.MQTTPassword).
		SetKeepAlive(30 * time.Second).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(5 * time.Second).
		SetMaxReconnectInterval(30 * time.Second).
		SetCleanSession(true).
		SetOrderMatters(false)
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		s.Log.Info("terhubung ke broker MQTT", "url", rt.MQTTURL)
		filters := map[string]byte{
			prefix + "/+/tele": 0, prefix + "/+/status": 1, prefix + "/+/state": 1,
			prefix + "/+/cmd/ack": 1, prefix + "/+/settings/state": 1, prefix + "/+/alarm": 1,
		}
		if t := c.SubscribeMultiple(filters, func(_ mqtt.Client, m mqtt.Message) {
			s.handleMessage(prefix, m.Topic(), m.Payload())
		}); t.WaitTimeout(10*time.Second) && t.Error() != nil {
			s.Log.Error("gagal subscribe MQTT", "err", t.Error())
		}
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		s.Log.Warn("koneksi MQTT terputus, mencoba menyambung ulang", "err", err)
	})
	b := &bridge{client: mqtt.NewClient(opts), prefix: prefix}
	b.client.Connect() // dengan ConnectRetry, berjalan di latar sampai berhasil
	s.mu.Lock()
	s.bridge = b
	s.mu.Unlock()
}

func (s *Service) publish(code, sub string, payload any) error {
	s.mu.RLock()
	b := s.bridge
	s.mu.RUnlock()
	if b == nil || !b.client.IsConnectionOpen() {
		return errors.New("broker tidak terhubung")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	t := b.client.Publish(b.prefix+"/"+code+"/"+sub, 1, false, raw)
	if !t.WaitTimeout(5 * time.Second) {
		return errors.New("broker tidak merespons")
	}
	return t.Error()
}

// ---- Pesan masuk ----

type telePayload struct {
	TS   *float64 `json:"ts"`
	Dist *float64 `json:"dist"` // jarak sensor ke muka air (m)
	WL   *float64 `json:"wl"`   // alternatif: elevasi langsung dari perangkat (m)
	Batt *float64 `json:"batt"`
	RSSI *float64 `json:"rssi"`
	GP   *float64 `json:"gp"`
}

type ackPayload struct {
	CmdID  string `json:"cmd_id"`
	Seq    int    `json:"seq"`
	Status string `json:"status"`
	Code   *int   `json:"code"`
}

type alarmPayload struct {
	Code   string   `json:"code"`
	Active bool     `json:"active"`
	Value  *float64 `json:"value"`
}

// Kode alarm dari PLC dan pesannya.
var deviceAlarms = map[string]struct{ Severity, Message string }{
	"WL_SENSOR":      {"kritis", "Sensor level air bermasalah"},
	"VFD_FAULT":      {"kritis", "Inverter mengalami gangguan"},
	"VFD_COMM":       {"kritis", "Komunikasi PLC ke inverter putus"},
	"OPEN_TIMEOUT":   {"kritis", "Pintu tidak mencapai posisi buka dalam batas waktu"},
	"CLOSE_TIMEOUT":  {"kritis", "Pintu tidak mencapai posisi tutup dalam batas waktu"},
	"LIMIT_CONFLICT": {"kritis", "Limit switch buka dan tutup aktif bersamaan"},
	"ESTOP":          {"kritis", "Tombol darurat (emergency stop) ditekan"},
	"BATT_LOW":       {"peringatan", "Tegangan baterai rendah"},
	"TEMP_HIGH":      {"peringatan", "Suhu panel terlalu tinggi"},
	"POS_DEVIATION":  {"peringatan", "Posisi pintu menyimpang dari target"},
}

func (s *Service) handleMessage(prefix, topic string, payload []byte) {
	rest := strings.TrimPrefix(topic, prefix+"/")
	code, sub, ok := strings.Cut(rest, "/")
	if !ok || code == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st, err := s.Store.StationByCode(ctx, code)
	if err != nil {
		return // stasiun belum didaftarkan Administrator: abaikan
	}
	if !st.IsActive {
		return
	}
	switch sub {
	case "tele":
		s.onTele(ctx, st, payload)
	case "status":
		var p struct {
			Online bool `json:"online"`
		}
		if json.Unmarshal(payload, &p) == nil {
			_ = s.Store.SetDeviceOnline(ctx, st.ID, p.Online)
			s.PublishStation(ctx, st.ID)
		}
	case "state":
		if !st.IsGate() {
			return
		}
		var g store.GateState
		if json.Unmarshal(payload, &g) == nil {
			g.Mode = strings.ToUpper(g.Mode)
			g.Gate = strings.ToUpper(g.Gate)
			g.Motor = strings.ToUpper(g.Motor)
			_ = s.Store.UpdateGateState(ctx, st.ID, g, time.Now())
			s.PublishStation(ctx, st.ID)
		}
	case "cmd/ack":
		s.onAck(ctx, st, payload)
	case "settings/state":
		if st.IsGate() && json.Valid(payload) {
			_ = s.Store.UpdateAppliedSettings(ctx, st.ID, payload)
			s.PublishStation(ctx, st.ID)
		}
	case "alarm":
		s.onDeviceAlarm(ctx, st, payload)
	}
}

func (s *Service) onTele(ctx context.Context, st *store.Station, payload []byte) {
	var p telePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		s.Log.Warn("format data tele tidak valid", "station", st.Code, "err", err)
		return
	}
	now := time.Now()
	ts := now
	if p.TS != nil && *p.TS > 1e9 {
		t := time.Unix(int64(*p.TS), 0)
		if t.Before(now.Add(5*time.Minute)) && t.After(now.Add(-30*24*time.Hour)) {
			ts = t
		}
	}
	pt := store.Point{TS: ts.Truncate(time.Second), Battery: p.Batt, Signal: p.RSSI}
	switch {
	case p.Dist != nil:
		d := math.Max(0, *p.Dist) // pembacaan minus dianggap 0
		if st.DryCalib && d > 0 {
			if ok, err := s.Store.ApplyDryCalib(ctx, st, d); err != nil {
				s.Log.Error("kalibrasi sungai kering", "station", st.Code, "err", err)
			} else if ok {
				st.SensorHeight, st.LevelOffset = d, 0
				s.Log.Info("kalibrasi sungai kering", "station", st.Code, "tinggi_sensor", d)
			}
		}
		e := st.Elevation(d)
		pt.Distance, pt.Elevation = &d, &e
	case p.WL != nil:
		e := *p.WL + st.LevelOffset
		pt.Elevation = &e
	}
	if st.IsGate() {
		pt.GatePosition = p.GP
	}
	if pt.Elevation == nil && pt.Battery == nil && pt.Signal == nil {
		return
	}
	latest, err := s.Store.InsertTelemetry(ctx, st.ID, pt)
	if err != nil {
		s.Log.Error("gagal menyimpan data", "station", st.Code, "err", err)
		return
	}
	if !latest {
		return // data susulan (riwayat): disimpan saja, tidak memengaruhi status & alarm
	}
	if pt.Elevation != nil {
		s.EvaluateLevel(ctx, st, pt.Elevation)
	}
	s.PublishStation(ctx, st.ID)
	s.Hub.Publish("reading", map[string]any{
		"station": st.Code, "ts": pt.TS, "elevation": round3(pt.Elevation), "distance": round3(pt.Distance),
		"battery": round2(pt.Battery), "signal": round0(pt.Signal), "gatePosition": round1(pt.GatePosition),
	})
}

func (s *Service) onAck(ctx context.Context, st *store.Station, payload []byte) {
	var a ackPayload
	if json.Unmarshal(payload, &a) != nil {
		return
	}
	id := a.CmdID
	if id == "" && a.Seq > 0 {
		id, _ = s.Store.CommandIDBySeq(ctx, st.ID, a.Seq)
	}
	if id == "" {
		return
	}
	status := strings.ToUpper(a.Status)
	switch status {
	case "ACCEPTED", "REJECTED", "DONE", "FAILED":
	default:
		return
	}
	c, err := s.Store.UpdateCommandStatus(ctx, id, status, a.Code)
	if err != nil {
		return
	}
	s.Hub.Publish("command", s.CommandView(*c, st.Code))
	if (c.Command == "STOP" || c.Command == "SET_MODE") && (status == "ACCEPTED" || status == "DONE") {
		if old, err := s.Store.SupersedeCommands(ctx, st.ID, c.ID); err == nil {
			for _, o := range old {
				s.Hub.Publish("command", s.CommandView(o, st.Code))
			}
		}
	}
}

func (s *Service) onDeviceAlarm(ctx context.Context, st *store.Station, payload []byte) {
	var p alarmPayload
	if json.Unmarshal(payload, &p) != nil || p.Code == "" {
		return
	}
	code := strings.ToUpper(p.Code)
	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()
	active, _ := s.Store.ActiveAlarm(ctx, st.ID, "device", code)
	switch {
	case p.Active && active == nil:
		info, ok := deviceAlarms[code]
		if !ok {
			info.Severity, info.Message = "peringatan", "Alarm perangkat: "+code
		}
		a := &store.Alarm{StationID: st.ID, Kind: "device", Code: code, Severity: info.Severity, Message: info.Message, Value: p.Value}
		if s.Store.OpenAlarm(ctx, a) == nil {
			s.alarmChanged()
		}
	case !p.Active && active != nil:
		if s.Store.ClearAlarm(ctx, active.ID) == nil {
			s.alarmChanged()
		}
	}
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
