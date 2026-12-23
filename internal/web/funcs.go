package web

import (
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"awlr/internal/core"
	"awlr/internal/store"
)

// Zona waktu Indonesia. Tanpa musim panas, jadi zona tetap sudah tepat.
type tzZone struct {
	Code, Label, IANA string
	Offset            int // jam dari UTC
	Loc               *time.Location
}

var zones = []tzZone{
	{"WIB", "WIB (UTC+7): Jawa, Sumatra, Kalimantan Barat & Tengah", "Asia/Jakarta", 7, time.FixedZone("WIB", 7*3600)},
	{"WITA", "WITA (UTC+8): Bali, NTB, NTT, Sulawesi, Kalimantan Timur & Selatan", "Asia/Makassar", 8, time.FixedZone("WITA", 8*3600)},
	{"WIT", "WIT (UTC+9): Maluku dan Papua", "Asia/Jayapura", 9, time.FixedZone("WIT", 9*3600)},
}

// zoneOf mengembalikan zona dengan kode tersebut; kode tak dikenal dianggap WIB.
func zoneOf(code string) tzZone {
	for _, z := range zones {
		if z.Code == code {
			return z
		}
	}
	return zones[0]
}

// userZone: zona waktu tampilan pengguna yang sedang masuk (tamu memakai WIB).
func userZone(r *http.Request) tzZone {
	if u := currentUser(r); u != nil {
		return zoneOf(u.Timezone)
	}
	return zones[0]
}

// zoneFuncs: fungsi template yang bergantung pada zona waktu pengguna.
func zoneFuncs(z tzZone) template.FuncMap {
	f := func(t time.Time) string { return t.In(z.Loc).Format("02-01-2006 15.04.05") }
	return template.FuncMap{
		"fmtTime": f,
		"fmtTimeP": func(t *time.Time) string {
			if t == nil {
				return "-"
			}
			return f(*t)
		},
		"tz":     func() string { return z.Code },
		"tzIANA": func() string { return z.IANA },
		"tzOff":  func() int { return z.Offset },
	}
}

var funcMap = mergeFuncs(zoneFuncs(zones[0]), template.FuncMap{
	"offsetCM": offsetCM,
	"inputCM": func(m float64) string {
		return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(m*100, 'f', 1, 64), "0"), ".")
	},
	"icon": icon,
	"help": help,
	"isoTime": func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	},
	"num": fmtNum,
	"numP": func(p *float64, dec int) string {
		if p == nil {
			return "-"
		}
		return fmtNum(*p, dec)
	},
	"inputNum": func(p *float64) string {
		if p == nil {
			return ""
		}
		return strconv.FormatFloat(*p, 'f', -1, 64)
	},
	"inputF":     func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) },
	"roleLabel":  store.RoleLabel,
	"kindLabel":  store.KindLabel,
	"alertLabel": store.AlertLabel,
	"initial": func(name string) string {
		for _, r := range strings.TrimSpace(name) {
			return strings.ToUpper(string(r))
		}
		return "?"
	},
	"auditDetail": auditDetail,
	"mapsURL": func(lat, lng float64) string {
		return "https://www.google.com/maps?q=" + strconv.FormatFloat(lat, 'f', 6, 64) + "," + strconv.FormatFloat(lng, 'f', 6, 64)
	},
	"json": func(v any) template.JS {
		b, _ := json.Marshal(v)
		return template.JS(b)
	},
	"mb":            func(n int64) string { return strconv.FormatFloat(float64(n)/(1<<20), 'f', 2, 64) + " MB" },
	"add":           func(a, b int) int { return a + b },
	"sub":           func(a, b int) int { return a - b },
	"severityLabel": severityLabel,
	"seq": func(n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = i + 1
		}
		return out
	},
	"dict": func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[fmt.Sprint(kv[i])] = kv[i+1]
		}
		return m
	},
})

func mergeFuncs(a, b template.FuncMap) template.FuncMap {
	for k, v := range b {
		a[k] = v
	}
	return a
}

// fmtNum memformat angka gaya Indonesia: koma desimal, titik ribuan.
func fmtNum(f float64, dec int) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "-"
	}
	s := strconv.FormatFloat(math.Abs(f), 'f', dec, 64)
	intPart, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if frac != "" {
		out += "," + frac
	}
	if f < 0 && strings.Trim(out, "0.,") != "" {
		out = "-" + out
	}
	return out
}

func severityLabel(s string) string {
	switch s {
	case "kritis":
		return "Kritis"
	case "peringatan":
		return "Peringatan"
	case "waspada", "siaga", "awas":
		return store.AlertLabel(s)
	}
	return s
}

// Ikon garis (gaya Lucide, lisensi ISC) — sengaja tanpa emoji.
var icons = map[string]string{
	"map":       `<polygon points="3 6 9 3 15 6 21 3 21 18 15 21 9 18 3 21"/><line x1="9" y1="3" x2="9" y2="18"/><line x1="15" y1="6" x2="15" y2="21"/>`,
	"activity":  `<polyline points="22 12 18 12 15 21 9 3 6 12 2 12"/>`,
	"bell":      `<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/>`,
	"pin":       `<path d="M20 10c0 6-8 12-8 12s-8-6-8-12a8 8 0 0 1 16 0Z"/><circle cx="12" cy="10" r="3"/>`,
	"users":     `<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>`,
	"sliders":   `<line x1="4" y1="21" x2="4" y2="14"/><line x1="4" y1="10" x2="4" y2="3"/><line x1="12" y1="21" x2="12" y2="12"/><line x1="12" y1="8" x2="12" y2="3"/><line x1="20" y1="21" x2="20" y2="16"/><line x1="20" y1="12" x2="20" y2="3"/><line x1="1" y1="14" x2="7" y2="14"/><line x1="9" y1="8" x2="15" y2="8"/><line x1="17" y1="16" x2="23" y2="16"/>`,
	"file":      `<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/>`,
	"logout":    `<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/>`,
	"download":  `<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/>`,
	"plus":      `<line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/>`,
	"search":    `<circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/>`,
	"info":      `<circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/>`,
	"alert":     `<path d="M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/>`,
	"clock":     `<circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/>`,
	"up":        `<line x1="12" y1="19" x2="12" y2="5"/><polyline points="5 12 12 5 19 12"/>`,
	"down":      `<line x1="12" y1="5" x2="12" y2="19"/><polyline points="19 12 12 19 5 12"/>`,
	"stop":      `<rect x="5" y="5" width="14" height="14" rx="2"/>`,
	"edit":      `<path d="M12 20h9"/><path d="M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z"/>`,
	"trash":     `<polyline points="3 6 5 6 21 6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>`,
	"x":         `<line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/>`,
	"bot":       `<rect x="4" y="8" width="16" height="12" rx="3"/><path d="M12 8V4"/><circle cx="12" cy="3" r="1"/><circle cx="9" cy="14" r="1.2"/><circle cx="15" cy="14" r="1.2"/><path d="M2 13v3M22 13v3"/>`,
	"save":      `<path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z"/><polyline points="17 21 17 13 7 13 7 21"/><polyline points="7 3 7 8 15 8"/>`,
	"check":     `<polyline points="20 6 9 17 4 12"/>`,
	"menu":      `<line x1="3" y1="12" x2="21" y2="12"/><line x1="3" y1="6" x2="21" y2="6"/><line x1="3" y1="18" x2="21" y2="18"/>`,
	"ruler":     `<path d="M21.3 15.3a2.4 2.4 0 0 1 0 3.4l-2.6 2.6a2.4 2.4 0 0 1-3.4 0L2.7 8.7a2.41 2.41 0 0 1 0-3.4l2.6-2.6a2.41 2.41 0 0 1 3.4 0Z"/><path d="m14.5 12.5 2-2"/><path d="m11.5 9.5 2-2"/><path d="m8.5 6.5 2-2"/><path d="m17.5 15.5 2-2"/>`,
	"waves":     `<path d="M2 6c.6.5 1.2 1 2.5 1C7 7 7 5 9.5 5c2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1"/><path d="M2 12c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1"/><path d="M2 18c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1"/>`,
	"awlr":      `<path d="M17 21V6a3 3 0 0 0-3-3H7a3 3 0 0 0-3 3v2M13 21h8"/><rect x="2" y="8" width="7" height="3" rx="1.5"/>`,
	"gatewater": `<path d="M4.5 3v18M19.5 3v18"/><rect x="7.5" y="4.5" width="9" height="8" rx="1"/><path d="M7.5 8.5h9"/><path d="M4.5 17.5c1.3-1.1 2.5-1.1 3.8 0s2.5 1.1 3.7 0 2.5-1.1 3.7 0 2.5 1.1 3.8 0"/>`,
	"gate":      `<path d="M3 21h18"/><path d="M5 21V4h14v17"/><path d="M5 10h14"/><path d="M5 15h14"/>`,
	"refresh":   `<polyline points="23 4 23 10 17 10"/><path d="M20.49 15a9 9 0 1 1-2.12-9.36L23 10"/>`,
	"eye":       `<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>`,
	"key":       `<circle cx="7.5" cy="15.5" r="5.5"/><path d="m21 2-9.6 9.6"/><path d="m15.5 7.5 3 3L22 7l-3-3"/>`,
	"left":      `<polyline points="15 18 9 12 15 6"/>`,
	"chev":      `<polyline points="6 9 12 15 18 9"/>`,
	"arrowleft": `<line x1="19" y1="12" x2="5" y2="12"/><polyline points="12 19 5 12 12 5"/>`,
	"right":     `<polyline points="9 18 15 12 9 6"/>`,
	"droplet":   `<path d="M12 2.7c-.3 0-.6.1-.8.4C9.4 5.3 6 9.6 6 13.5a6 6 0 0 0 12 0c0-3.9-3.4-8.2-5.2-10.4a1 1 0 0 0-.8-.4z"/>`,
	"sun":       `<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/>`,
	"moon":      `<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>`,
	"external":  `<path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><polyline points="15 3 21 3 21 9"/><line x1="10" y1="14" x2="21" y2="3"/>`,
	"battery":   `<rect x="2" y="7" width="16" height="10" rx="2"/><line x1="22" y1="11" x2="22" y2="13"/>`,
	"signal":    `<path d="M5 12.55a11 11 0 0 1 14.08 0"/><path d="M1.42 9a16 16 0 0 1 21.16 0"/><path d="M8.53 16.11a6 6 0 0 1 6.95 0"/><line x1="12" y1="20" x2="12.01" y2="20"/>`,
	"user":      `<path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>`,
	"target":    `<circle cx="12" cy="12" r="10"/><line x1="22" y1="12" x2="18" y2="12"/><line x1="6" y1="12" x2="2" y2="12"/><line x1="12" y1="6" x2="12" y2="2"/><line x1="12" y1="22" x2="12" y2="18"/>`,
	"chart":     `<path d="M3 3v18h18"/><path d="m19 9-5 5-4-4-3 3"/>`,
}

func icon(name string) template.HTML {
	p, ok := icons[name]
	if !ok {
		return ""
	}
	return template.HTML(`<svg class="ic" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` + p + `</svg>`)
}

var auditKeyLabels = map[string]string{
	"nama": "Nama", "jenis": "Jenis", "kode_lama": "Kode lama", "aktif": "Aktif", "peran": "Peran",
	"format": "Format", "baris": "Jumlah baris", "tinggi_lama": "Tinggi sensor lama", "tinggi_baru": "Tinggi sensor baru",
	"koreksi_lama": "Koreksi lama", "koreksi_baru": "Koreksi baru", "papan_duga": "Papan duga",
	"hitung_ulang_riwayat": "Hitung ulang riwayat", "mqtt_url": "Broker", "mqtt_username": "Pengguna MQTT",
	"mqtt_prefix": "Awalan topik", "jumlah_stasiun": "Jumlah stasiun", "stale_seconds": "Batas offline (detik)",
}

// auditDetail mengubah rincian JSON log menjadi kalimat singkat yang mudah dibaca.
func auditDetail(raw json.RawMessage) string {
	var m map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil || len(m) == 0 {
		return ""
	}
	if cmd, ok := m["perintah"].(string); ok {
		var val *string
		if v, ok := m["nilai"].(string); ok {
			val = &v
		}
		return core.CommandLabel(cmd, val)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := m[k]
		if k == "id" || v == nil || v == "" {
			continue
		}
		label, ok := auditKeyLabels[k]
		if !ok {
			label = strings.ToUpper(k[:1]) + strings.ReplaceAll(k[1:], "_", " ")
		}
		var txt string
		switch x := v.(type) {
		case bool:
			txt = map[bool]string{true: "Ya", false: "Tidak"}[x]
		case float64:
			txt = strings.Replace(strconv.FormatFloat(x, 'f', -1, 64), ".", ",", 1)
		case string:
			txt = x
			switch k {
			case "jenis":
				txt = store.KindLabel(x)
			case "peran":
				txt = store.RoleLabel(x)
			}
		default:
			b, _ := json.Marshal(x)
			txt = string(b)
		}
		parts = append(parts, label+": "+txt)
	}
	return strings.Join(parts, " · ")
}

// offsetCM menampilkan koreksi dalam cm bertanda, contoh "+10 cm" atau "-2,5 cm".
func offsetCM(m float64) string {
	cm := math.Round(m*1000) / 10
	if cm == 0 {
		return "0 cm"
	}
	v := strings.TrimRight(strings.TrimRight(strconv.FormatFloat(math.Abs(cm), 'f', 1, 64), "0"), ".")
	v = strings.Replace(v, ".", ",", 1)
	if cm > 0 {
		return "+" + v + " cm"
	}
	return "-" + v + " cm"
}
