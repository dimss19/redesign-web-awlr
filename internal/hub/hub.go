// Package hub menyiarkan event realtime ke browser lewat Server-Sent Events.
package hub

import (
	"encoding/json"
	"sync"
)

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// Msg adalah event yang sudah dikodekan beserta kode stasiun pemiliknya (kosong = umum).
type Msg struct {
	Type    string
	Station string
	Raw     []byte
}

// StationScoped dipenuhi data event milik satu stasiun, agar bisa disaring per pengguna.
type StationScoped interface{ StationCode() string }

type Hub struct {
	mu   sync.Mutex
	subs map[chan Msg]struct{}
}

func New() *Hub { return &Hub{subs: map[chan Msg]struct{}{}} }

func (h *Hub) Subscribe() chan Msg {
	ch := make(chan Msg, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) Unsubscribe(ch chan Msg) {
	h.mu.Lock()
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
	h.mu.Unlock()
}

// Publish mengirim event ke semua pelanggan; pelanggan yang lambat dilewati agar tidak memblokir.
func (h *Hub) Publish(typ string, data any) {
	b, err := json.Marshal(Event{Type: typ, Data: data})
	if err != nil {
		return
	}
	m := Msg{Type: typ, Raw: b}
	switch v := data.(type) {
	case StationScoped:
		m.Station = v.StationCode()
	case map[string]any:
		m.Station, _ = v["station"].(string)
	case map[string]string:
		m.Station = v["code"]
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- m:
		default:
		}
	}
}
