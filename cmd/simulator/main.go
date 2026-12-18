// Simulator stasiun AWLR untuk uji coba tanpa perangkat asli.
//
//	go run ./cmd/simulator -broker tcp://localhost:1884 \
//	   -stations "AWLR-KDR-01:awlr:5,AWLR-KDR-03:gate:3.8" -backfill 48h
//
// Format -stations: KODE:jenis:tinggi_sensor (jenis awlr atau gate).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"math/rand"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type station struct {
	code   string
	gate   bool
	height float64
	phase  float64
	base   float64
	client mqtt.Client
	prefix string

	mu       sync.Mutex
	mode     string
	pos      float64
	target   float64
	moving   string // "", OPEN, CLOSE
	cmdID    string
	cmdSeq   int
	spHi     *float64
	spLo     *float64
	gpMin    float64
	gpMax    float64
	estop    bool
	lastElev float64
}

func main() {
	broker := flag.String("broker", "tcp://localhost:1884", "alamat broker MQTT")
	user := flag.String("user", "", "username broker")
	pass := flag.String("pass", "", "password broker")
	prefix := flag.String("prefix", "awlr/v1", "awalan topik")
	list := flag.String("stations", "AWLR-KDR-01:awlr:5,AWLR-KDR-02:awlr:4.5,AWLR-KDR-03:gate:3.8", "daftar stasiun KODE:jenis:tinggi")
	interval := flag.Duration("interval", 10*time.Second, "interval kirim data")
	backfill := flag.Duration("backfill", 0, "kirim data riwayat mundur sepanjang durasi ini saat mulai (mis. 48h)")
	flag.Parse()

	var stations []*station
	for i, item := range strings.Split(*list, ",") {
		parts := strings.Split(strings.TrimSpace(item), ":")
		if len(parts) != 3 {
			log.Fatalf("format stasiun salah: %q", item)
		}
		h, err := strconv.ParseFloat(parts[2], 64)
		if err != nil {
			log.Fatalf("tinggi sensor salah: %q", item)
		}
		st := &station{code: parts[0], gate: parts[1] == "gate", height: h, phase: float64(i) * 1.7,
			base: h * 0.45, prefix: strings.Trim(*prefix, "/"), mode: "REMOTE", pos: 30, target: 30, gpMax: 100}
		stations = append(stations, st)
	}

	for _, st := range stations {
		st.connect(*broker, *user, *pass)
	}
	if *backfill > 0 {
		for _, st := range stations {
			st.backfill(*backfill)
		}
	}
	log.Printf("simulator berjalan untuk %d stasiun, interval %s. Tekan Ctrl+C untuk berhenti.", len(stations), *interval)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	tick := time.NewTicker(*interval)
	motor := time.NewTicker(time.Second)
	for _, st := range stations {
		st.sendTele(time.Now())
		st.sendState()
	}
	for {
		select {
		case <-stop:
			for _, st := range stations {
				st.pub("status", map[string]any{"online": false}, 1, true)
				st.client.Disconnect(300)
			}
			return
		case <-tick.C:
			for _, st := range stations {
				st.sendTele(time.Now())
				if st.gate {
					st.autoLogic()
				}
			}
		case <-motor.C:
			for _, st := range stations {
				if st.gate {
					st.stepMotor()
				}
			}
		}
	}
}

func (s *station) topic(sub string) string { return s.prefix + "/" + s.code + "/" + sub }

func (s *station) connect(broker, user, pass string) {
	lwt, _ := json.Marshal(map[string]any{"online": false})
	opts := mqtt.NewClientOptions().AddBroker(broker).SetClientID(fmt.Sprintf("sim-%s-%d", s.code, rand.Intn(1e6))).
		SetUsername(user).SetPassword(pass).SetAutoReconnect(true).SetKeepAlive(30*time.Second).SetOrderMatters(false).
		SetWill(s.topic("status"), string(lwt), 1, true)
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		s.pub("status", map[string]any{"online": true, "fw": "sim-1.0"}, 1, true)
		if s.gate {
			c.Subscribe(s.topic("cmd"), 1, func(_ mqtt.Client, m mqtt.Message) { s.onCmd(m.Payload()) })
			c.Subscribe(s.topic("settings/set"), 1, func(_ mqtt.Client, m mqtt.Message) { s.onSettings(m.Payload()) })
		}
	})
	s.client = mqtt.NewClient(opts)
	if t := s.client.Connect(); t.Wait() && t.Error() != nil {
		log.Fatalf("%s gagal terhubung ke broker: %v", s.code, t.Error())
	}
}

func (s *station) pub(sub string, v any, qos byte, retain bool) {
	b, _ := json.Marshal(v)
	s.client.Publish(s.topic(sub), qos, retain, b).Wait()
}

// elevation menghasilkan elevasi sintetis: pola harian + gelombang lambat + derau.
func (s *station) elevation(t time.Time) float64 {
	h := float64(t.Unix()) / 3600
	e := s.base + 0.6*math.Sin(2*math.Pi*h/24+s.phase) + 0.25*math.Sin(2*math.Pi*h/7.3+s.phase*2) + rand.Float64()*0.03
	if s.gate {
		e -= s.pos / 100 * 0.3 // pintu terbuka menurunkan muka air hulu
	}
	return math.Max(0.05, e)
}

func (s *station) sendTele(t time.Time) {
	s.mu.Lock()
	elev := s.elevation(t)
	s.lastElev = elev
	dist := math.Round((s.height-elev)*1000) / 1000
	p := map[string]any{"ts": t.Unix(), "dist": dist, "batt": math.Round((12.4+rand.Float64()*0.9)*100) / 100,
		"rssi": 55 + rand.Intn(35)}
	if s.gate {
		p["gp"] = math.Round(s.pos*10) / 10
	}
	s.mu.Unlock()
	s.pub("tele", p, 0, false)
}

func (s *station) backfill(d time.Duration) {
	start := time.Now().Add(-d)
	n := 0
	for t := start; t.Before(time.Now().Add(-time.Minute)); t = t.Add(5 * time.Minute) {
		s.sendTele(t)
		n++
		if n%50 == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	log.Printf("%s: %d data riwayat dikirim", s.code, n)
}

func (s *station) gateStatus() string {
	switch {
	case s.moving == "OPEN":
		return "OPENING"
	case s.moving == "CLOSE":
		return "CLOSING"
	case s.pos <= 0.5:
		return "CLOSED"
	case s.pos >= 99.5:
		return "OPEN"
	}
	return "STOPPED"
}

func (s *station) sendState() {
	s.mu.Lock()
	motor := "STOP"
	if s.moving != "" {
		motor = s.moving
	}
	ilk, code := true, 0
	if s.estop {
		ilk, code = false, 1
	}
	st := map[string]any{"mode": s.mode, "gate": s.gateStatus(), "motor": motor, "gp": math.Round(s.pos*10) / 10,
		"lim_open": s.pos >= 99.5, "lim_close": s.pos <= 0.5, "ilk_ok": ilk, "ilk_code": code}
	s.mu.Unlock()
	s.pub("state", st, 1, true)
}

func (s *station) ack(id string, seq int, status string, code int) {
	s.pub("cmd/ack", map[string]any{"cmd_id": id, "seq": seq, "status": status, "code": code, "ts": time.Now().Unix()}, 1, false)
}

func (s *station) onCmd(raw []byte) {
	var c struct {
		ID    string          `json:"cmd_id"`
		Seq   int             `json:"seq"`
		Cmd   string          `json:"cmd"`
		Value json.RawMessage `json:"value"`
		TS    int64           `json:"ts"`
		TTL   int64           `json:"ttl"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return
	}
	time.Sleep(400 * time.Millisecond) // waktu proses PLC
	if c.TS+c.TTL < time.Now().Unix() {
		s.ack(c.ID, c.Seq, "REJECTED", 12)
		return
	}
	s.mu.Lock()
	reject := func(code int) { s.mu.Unlock(); s.ack(c.ID, c.Seq, "REJECTED", code) }
	switch c.Cmd {
	case "STOP":
		s.moving, s.cmdID = "", ""
		s.mu.Unlock()
		s.ack(c.ID, c.Seq, "ACCEPTED", 0)
		s.sendState()
		s.ack(c.ID, c.Seq, "DONE", 0)
		return
	case "SET_MODE":
		var m string
		_ = json.Unmarshal(c.Value, &m)
		s.mode, s.moving, s.cmdID = m, "", ""
		s.mu.Unlock()
		s.ack(c.ID, c.Seq, "ACCEPTED", 0)
		s.sendState()
		s.ack(c.ID, c.Seq, "DONE", 0)
		return
	}
	if s.mode == "AUTO" {
		reject(10)
		return
	}
	if s.mode == "LOCAL" {
		reject(11)
		return
	}
	switch c.Cmd {
	case "OPEN":
		if s.pos >= s.gpMax-0.5 {
			reject(5)
			return
		}
		s.target = s.gpMax
	case "CLOSE":
		if s.pos <= s.gpMin+0.5 {
			reject(5)
			return
		}
		s.target = s.gpMin
	case "SET_POSITION":
		var v float64
		if json.Unmarshal(c.Value, &v) != nil || v < s.gpMin || v > s.gpMax {
			reject(6)
			return
		}
		s.target = v
	default:
		reject(13)
		return
	}
	if s.target > s.pos {
		s.moving = "OPEN"
	} else if s.target < s.pos {
		s.moving = "CLOSE"
	}
	s.cmdID, s.cmdSeq = c.ID, c.Seq
	done := s.moving == ""
	s.mu.Unlock()
	s.ack(c.ID, c.Seq, "ACCEPTED", 0)
	if done {
		s.ack(c.ID, c.Seq, "DONE", 0)
	}
	s.sendState()
}

// stepMotor menggerakkan pintu 2% per detik menuju target.
func (s *station) stepMotor() {
	s.mu.Lock()
	if s.moving == "" {
		s.mu.Unlock()
		return
	}
	step := 2.0
	if s.moving == "OPEN" {
		s.pos = math.Min(s.target, s.pos+step)
	} else {
		s.pos = math.Max(s.target, s.pos-step)
	}
	finished := math.Abs(s.pos-s.target) < 0.01
	id, seq := s.cmdID, s.cmdSeq
	if finished {
		s.moving, s.cmdID = "", ""
	}
	s.mu.Unlock()
	s.sendState()
	if finished && id != "" {
		s.ack(id, seq, "DONE", 0)
	}
}

func (s *station) onSettings(raw []byte) {
	var p struct {
		SPHi  *float64 `json:"sp_hi"`
		SPLo  *float64 `json:"sp_lo"`
		GPMin float64  `json:"gp_min"`
		GPMax float64  `json:"gp_max"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	s.mu.Lock()
	s.spHi, s.spLo, s.gpMin, s.gpMax = p.SPHi, p.SPLo, p.GPMin, p.GPMax
	s.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	s.pub("settings/state", map[string]any{"sp_hi": p.SPHi, "sp_lo": p.SPLo, "gp_min": p.GPMin, "gp_max": p.GPMax}, 1, true)
}

// autoLogic meniru logika AUTO di PLC: buka/tutup 10% bila elevasi di luar batas.
func (s *station) autoLogic() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mode != "AUTO" || s.spHi == nil || s.spLo == nil || s.moving != "" {
		return
	}
	switch {
	case s.lastElev > *s.spHi && s.pos < s.gpMax:
		s.target, s.moving = math.Min(s.gpMax, s.pos+10), "OPEN"
	case s.lastElev < *s.spLo && s.pos > s.gpMin:
		s.target, s.moving = math.Max(s.gpMin, s.pos-10), "CLOSE"
	}
}
