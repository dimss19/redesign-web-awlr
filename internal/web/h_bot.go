package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"awlr/internal/core"
	"awlr/internal/store"
)

// Bot kata kunci: tanpa AI, hanya membaca data yang boleh dilihat pengguna.

type botReply struct {
	Text  string   `json:"text"`
	Chips []string `json:"chips,omitempty"`
}

var botChips = []string{"Ringkasan semua stasiun", "Alarm aktif", "Stasiun offline", "Status pintu", "Bantuan"}

func (s *Server) apiBot(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Q    string `json:"q"`
		Prev string `json:"prev"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Pertanyaan tidak terbaca"})
		return
	}
	q := strings.TrimSpace(body.Q)
	if q == "" || len([]rune(q)) > 300 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Tulis pertanyaan 1-300 huruf"})
		return
	}
	views, err := s.stationViews(r)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Gagal memuat data stasiun"})
		return
	}
	prev := strings.TrimSpace(firstRunes(body.Prev, 300))
	// Pertanyaan lanjutan pendek ("baterainya?") memakai stasiun dari pertanyaan sebelumnya.
	if pq := botNorm(q); prev != "" && len(botFindStations(pq, views)) == 0 && len(strings.Fields(pq)) <= 3 &&
		!has(pq, "semua", "stasiun", "alarm", "offline", "ringkasan", "bantuan") {
		for _, v := range botFindStations(botNorm(prev), views) {
			q += " " + v.Code
		}
	}
	reply, sure := s.botAnswer(r, q, views)
	if !sure && s.LLM != nil {
		rq, err := s.LLM.Rewrite(r.Context(), currentUser(r).ID, q, prev, views)
		if err != nil {
			s.Log.Warn("bot AI", "err", err)
		} else {
			s.Log.Info("bot AI", "q", q, "jadi", rq)
		}
		if err == nil && rq != "" {
			if r2, ok := s.botAnswer(r, rq, views); ok {
				reply = r2
			}
		}
	}
	writeJSON(w, http.StatusOK, reply)
}

func firstRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// botAnswer: jawaban dan apakah bot yakin (tidak yakin = boleh dicoba lewat AI).
func (s *Server) botAnswer(r *http.Request, raw string, views []core.StationView) (botReply, bool) {
	q := botNorm(raw)
	z := userZone(r)
	at := func(t time.Time) string { return t.In(z.Loc).Format("02/01/2006 15.04") + " " + z.Code }

	if has(q, "terima kasih", "makasih", "trims", "thanks", "thank you", "tengkyu") {
		return botReply{Text: "Sama-sama. Silakan tanya lagi kapan saja."}, true
	}
	if q == "p" || hasWord(q, "halo", "hai", "hi", "hello", "hallo", "pagi", "siang", "sore", "malam", "assalamualaikum", "permisi", "tes", "test") && len(strings.Fields(q)) <= 3 {
		return botReply{Text: "Halo! Saya TerraAI, asisten data AWLR. Tanya soal muka air, alarm, pintu, baterai, atau cara memakai web ini.", Chips: botChips}, true
	}
	if has(q, "bantuan", "help", "bisa apa", "menu", "contoh pertanyaan", "perintah apa", "cara pakai bot", "cara bertanya") {
		return botReply{Text: botHelp, Chips: botChips}, true
	}

	howTo := has(q, "apa itu", "apa arti", "artinya", "beda", "perbedaan", "maksud", " cara ", "kenapa", "mengapa", "apakah bisa", "bisakah", "fungsi", "pengertian", "jelaskan")
	faq, faqScore := botFAQMatch(q)
	if howTo && faqScore > 0 {
		if has(q, "beda", "perbedaan", "bandingkan") {
			if all := botFAQAll(q); len(all) > 1 {
				return botReply{Text: strings.Join(all, "\n\n")}, true
			}
		}
		return botReply{Text: faq.A}, true
	}

	if st := botFindStations(q, views); len(st) > 0 {
		var parts []string
		for _, v := range st {
			parts = append(parts, s.botStation(r, q, v, at))
		}
		return botReply{Text: strings.Join(parts, "\n\n")}, true
	}

	out, ok, sure := s.botGlobal(r, q, views, at)
	if ok && sure {
		return botReply{Text: out}, true
	}
	if faqScore > 0 {
		return botReply{Text: faq.A}, false
	}
	if ok {
		return botReply{Text: out}, false
	}
	if len(views) == 0 {
		return botReply{Text: "Belum ada stasiun yang bisa Anda lihat. Minta administrator menambahkan akses stasiun."}, true
	}
	codes := make([]string, 0, len(views))
	for _, v := range views {
		codes = append(codes, v.Code)
	}
	return botReply{
		Text:  "Maaf, saya belum paham. Coba sebut kode stasiun (" + strings.Join(firstN(codes, 5), ", ") + ") atau kata kunci seperti: muka air, alarm, pintu, baterai, offline. Ketik \"bantuan\" untuk contoh.",
		Chips: botChips,
	}, false
}

const botHelp = `Contoh pertanyaan:
• "ringkasan" atau "kondisi semua stasiun"
• "muka air AWLR-KDR-01" atau cukup "kdr 1"
• "statistik kdr01 hari ini" (tertinggi, terendah, rata-rata 24 jam)
• "tren kdr01" (naik / turun dalam 3 jam)
• "pintu kdr03" atau "status pintu"
• "alarm aktif", "stasiun offline", "baterai lemah", "sinyal"
• "stasiun siaga", "elevasi tertinggi"
• "perintah terakhir kdr03", "ambang batas kdr01"
• "apa itu elevasi", "cara unduh laporan", "cara ganti password"`

// ---- Satu stasiun ----

func (s *Server) botStation(r *http.Request, q string, v core.StationView, at func(time.Time) string) string {
	head := v.Name + " (" + v.Code + ")"
	switch {
	case has(q, "perintah", "riwayat pintu", "log pintu"):
		return head + "\n" + s.botCommands(r, v, at)
	case has(q, "ambang", "batas", "threshold", "level siaga", "level waspada"):
		return head + "\n" + botThresholds(v)
	case has(q, "statistik", "rata", "tertinggi", "terendah", "maks", "minim", "max", "min ", "24 jam", "hari ini", "seharian"):
		return head + "\n" + s.botStats(r, v, 24*time.Hour, "24 jam terakhir")
	case has(q, "tren", "naik", "turun", "perubahan", "trend"):
		return head + "\n" + s.botStats(r, v, 3*time.Hour, "3 jam terakhir")
	case has(q, "pintu", "bukaan", "gate", "motor", "interlock"):
		if v.Gate == nil {
			return head + ": stasiun ini hanya sensor muka air, tidak punya pintu."
		}
		return head + "\n" + botGate(v.Gate)
	case has(q, "baterai", " aki ", "batre", "batere", "accu", "daya"):
		return head + ": baterai " + numOr(v.Battery, 2, " V") + ". " + botOnline(v, at)
	case has(q, "sinyal", "signal", "rssi", "jaringan"):
		return head + ": sinyal " + numOr(v.Signal, 0, "%") + " (" + botSignalLabel(v.Signal) + "). " + botOnline(v, at)
	case has(q, "lokasi", "alamat", "koordinat", "dimana", "di mana", "letak"):
		loc := "lokasi belum diisi"
		if v.Location != "" {
			loc = v.Location
		}
		return fmt.Sprintf("%s: %s. Koordinat %.5f, %.5f.", head, loc, v.Lat, v.Lng)
	case has(q, "online", "offline", "terhubung", "mati", "putus", "terakhir", "kapan"):
		return head + ": " + botOnline(v, at)
	}
	return head + "\n" + botSummary(v, at)
}

func botSummary(v core.StationView, at func(time.Time) string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "• Jenis: %s\n• %s\n", v.KindLabel, botOnline(v, at))
	fmt.Fprintf(&b, "• Elevasi muka air: %s (status %s)\n", numOr(v.Elevation, 3, " m"), v.AlertLabel)
	fmt.Fprintf(&b, "• Jarak sensor ke air: %s\n", numOr(v.Distance, 3, " m"))
	fmt.Fprintf(&b, "• Baterai: %s · Sinyal: %s", numOr(v.Battery, 2, " V"), numOr(v.Signal, 0, "%"))
	if v.Gate != nil {
		b.WriteString("\n" + botGate(v.Gate))
	}
	return b.String()
}

func botGate(g *core.GateView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "• Pintu: bukaan %s, mode %s, %s", numOr(g.Position, 1, "%"), botMode(g.Mode), botMotor(g.Motor))
	if g.LimitOpen {
		b.WriteString(", mentok terbuka penuh")
	}
	if g.LimitClose {
		b.WriteString(", tertutup rapat")
	}
	if g.InterlockOK {
		b.WriteString("\n• Pengaman: siap")
	} else {
		b.WriteString("\n• Pengaman: TERKUNCI. " + g.InterlockReason)
	}
	fmt.Fprintf(&b, "\n• Batas bukaan: %s%% s.d. %s%%", fmtNum(g.GateMin, 0), fmtNum(g.GateMax, 0))
	return b.String()
}

func botThresholds(v core.StationView) string {
	if len(v.Thresholds) == 0 {
		return "Ambang batas belum diatur. Administrator bisa mengisinya di Kelola Stasiun."
	}
	var lines []string
	for _, t := range v.Thresholds {
		lines = append(lines, "• "+t.Label+": "+fmtNum(t.Value, 2)+" m")
	}
	return strings.Join(lines, "\n") + "\nSekarang: " + numOr(v.Elevation, 3, " m") + " (" + v.AlertLabel + ")."
}

func (s *Server) botStats(r *http.Request, v core.StationView, span time.Duration, label string) string {
	st, err := s.Store.StationByCode(r.Context(), v.Code)
	if err != nil {
		return "Gagal memuat data."
	}
	to := time.Now()
	pts, err := s.Store.Series(r.Context(), st.ID, to.Add(-span), to, 0)
	if err != nil {
		return "Gagal memuat data."
	}
	var vals []float64
	for _, p := range pts {
		if p.Elevation != nil {
			vals = append(vals, *p.Elevation)
		}
	}
	if len(vals) == 0 {
		return "Tidak ada data elevasi dalam " + label + "."
	}
	mn, mx, sum := vals[0], vals[0], 0.0
	for _, x := range vals {
		mn, mx, sum = min(mn, x), max(mx, x), sum+x
	}
	d := vals[len(vals)-1] - vals[0]
	trend := "stabil"
	if d > 0.02 {
		trend = "naik " + fmtNum(d*100, 1) + " cm"
	} else if d < -0.02 {
		trend = "turun " + fmtNum(-d*100, 1) + " cm"
	}
	return fmt.Sprintf("Elevasi %s (%d data):\n• Tertinggi: %s m\n• Terendah: %s m\n• Rata-rata: %s m\n• Terakhir: %s m\n• Tren: %s",
		label, len(vals), fmtNum(mx, 3), fmtNum(mn, 3), fmtNum(sum/float64(len(vals)), 3), fmtNum(vals[len(vals)-1], 3), trend)
}

func (s *Server) botCommands(r *http.Request, v core.StationView, at func(time.Time) string) string {
	if v.Gate == nil {
		return "Stasiun ini tidak punya pintu, jadi tidak ada perintah."
	}
	st, err := s.Store.StationByCode(r.Context(), v.Code)
	if err != nil {
		return "Gagal memuat data."
	}
	cmds, err := s.Store.ListCommands(r.Context(), st.ID, 5)
	if err != nil {
		return "Gagal memuat riwayat perintah."
	}
	if len(cmds) == 0 {
		return "Belum ada perintah."
	}
	var lines []string
	for _, c := range cmds {
		cv := s.Svc.CommandView(c, v.Code)
		l := "• " + at(cv.CreatedAt) + " · " + cv.Label + " oleh " + cv.User + " → " + cv.StatusLabel
		if cv.Reason != "" {
			l += " (" + cv.Reason + ")"
		}
		lines = append(lines, l)
	}
	return "5 perintah terakhir:\n" + strings.Join(lines, "\n")
}

// ---- Semua stasiun ----

// botGlobal: teks, cocok, dan yakin (kata umum seperti "air" atau "status" = tidak yakin).
func (s *Server) botGlobal(r *http.Request, q string, views []core.StationView, at func(time.Time) string) (string, bool, bool) {
	if len(views) == 0 && !has(q, "alarm") {
		return "", false, false
	}
	sure := true
	switch {
	case has(q, "alarm", "peringatan", "notifikasi", "gangguan"):
		return s.botAlarms(r, at), true, sure
	case has(q, "offline", " mati ", "putus", "tidak aktif", "tidak terhubung", "tidak kirim", "tidak mengirim"):
		var off []string
		for _, v := range views {
			if !v.Online {
				off = append(off, "• "+v.Code+" "+v.Name+": "+botLastSeen(v, at))
			}
		}
		if len(off) == 0 {
			return fmt.Sprintf("Semua %d stasiun online.", len(views)), true, sure
		}
		return fmt.Sprintf("%d dari %d stasiun offline:\n%s", len(off), len(views), strings.Join(off, "\n")), true, sure
	case has(q, "online", "aktif", "terhubung"):
		n := 0
		for _, v := range views {
			if v.Online {
				n++
			}
		}
		return fmt.Sprintf("%d dari %d stasiun online.", n, len(views)), true, sure
	case has(q, "waspada", "siaga", "awas", "bahaya", "banjir", "status muka air", "kritis", "darurat"):
		var hit []string
		for _, v := range views {
			if v.Alert != "" {
				hit = append(hit, "• "+v.Code+" "+v.Name+": "+v.AlertLabel+" ("+numOr(v.Elevation, 3, " m")+")")
			}
		}
		if len(hit) == 0 {
			return "Semua stasiun berstatus Normal. Tidak ada yang Waspada, Siaga, atau Awas.", true, sure
		}
		return "Stasiun di atas ambang batas:\n" + strings.Join(hit, "\n"), true, sure
	case has(q, "baterai", " aki ", "batre", "batere", "accu"):
		list := botSorted(views, func(v core.StationView) *float64 { return v.Battery }, true)
		return "Baterai (dari yang terendah):\n" + botList(list, func(v core.StationView) string { return numOr(v.Battery, 2, " V") }), true, sure
	case has(q, "sinyal", "signal", "rssi"):
		list := botSorted(views, func(v core.StationView) *float64 { return v.Signal }, true)
		return "Sinyal (dari yang terlemah):\n" + botList(list, func(v core.StationView) string {
			return numOr(v.Signal, 0, "%") + " (" + botSignalLabel(v.Signal) + ")"
		}), true, sure
	case has(q, "pintu", "bukaan", "gate"):
		var lines []string
		for _, v := range views {
			if v.Gate != nil {
				g := v.Gate
				l := "• " + v.Code + " " + v.Name + ": bukaan " + numOr(g.Position, 1, "%") + ", " + botMode(g.Mode) + ", " + botMotor(g.Motor)
				if !g.InterlockOK {
					l += ", TERKUNCI: " + g.InterlockReason
				}
				lines = append(lines, l)
			}
		}
		if len(lines) == 0 {
			return "Tidak ada stasiun pintu air yang bisa Anda lihat.", true, sure
		}
		return "Status pintu air:\n" + strings.Join(lines, "\n"), true, sure
	case has(q, "tertinggi", "paling tinggi", "terendah", "paling rendah", "peringkat", "urut"):
		low := has(q, "terendah", "paling rendah")
		list := botSorted(views, func(v core.StationView) *float64 { return v.Elevation }, low)
		word := "tertinggi"
		if low {
			word = "terendah"
		}
		return "Elevasi muka air (dari yang " + word + "):\n" + botList(list, func(v core.StationView) string {
			return numOr(v.Elevation, 3, " m") + " " + v.AlertLabel
		}), true, sure
	case has(q, "jumlah stasiun", "berapa stasiun", "ada berapa"):
		return fmt.Sprintf("Anda bisa melihat %d stasiun.", len(views)), true, sure
	case has(q, "ringkasan", "rekap", "semua", "kondisi", "daftar", "stasiun", "muka air", "elevasi", "tinggi air", "level air", "air", "status", "laporan hari ini", "info"):
		sure = has(q, "ringkasan", "rekap", "semua stasiun", "daftar stasiun", "kondisi semua")
		var lines []string
		online := 0
		for _, v := range views {
			st := "offline"
			if v.Online {
				st, online = "online", online+1
			}
			lines = append(lines, "• "+v.Code+" "+v.Name+": "+numOr(v.Elevation, 3, " m")+", "+v.AlertLabel+", "+st)
		}
		return fmt.Sprintf("%d stasiun (%d online):\n%s\nSebut kode stasiun untuk detail.", len(views), online, strings.Join(lines, "\n")), true, sure
	}
	return "", false, false
}

func (s *Server) botAlarms(r *http.Request, at func(time.Time) string) string {
	active := true
	alarms, total, err := s.Store.ListAlarms(r.Context(), store.AlarmFilter{StationIDs: currentUser(r).AccessIDs(), Active: &active, Limit: 10})
	if err != nil {
		return "Gagal memuat alarm."
	}
	if total == 0 {
		return "Tidak ada alarm aktif. Aman."
	}
	lines := make([]string, 0, len(alarms))
	for _, a := range alarms {
		lines = append(lines, "• "+at(a.TriggeredAt)+" · "+a.StationCode+": "+a.Message)
	}
	more := ""
	if total > len(alarms) {
		more = fmt.Sprintf("\n...dan %d lagi. Buka menu Alarm untuk semua.", total-len(alarms))
	}
	return fmt.Sprintf("%d alarm aktif:\n%s%s", total, strings.Join(lines, "\n"), more)
}

// ---- Pencarian stasiun di kalimat ----

// botKey: huruf kecil, hanya huruf/angka, angka tanpa nol di depan ("KDR-01" -> "kdr1").
func botKey(s string) string {
	var b strings.Builder
	var num strings.Builder
	flush := func() {
		if num.Len() > 0 {
			n, _ := strconv.Atoi(num.String())
			b.WriteString(strconv.Itoa(n))
			num.Reset()
		}
	}
	for _, c := range strings.ToLower(s) {
		switch {
		case unicode.IsDigit(c):
			num.WriteRune(c)
		case unicode.IsLetter(c):
			flush()
			b.WriteRune(c)
		}
	}
	flush()
	return b.String()
}

func botFindStations(q string, views []core.StationView) []core.StationView {
	qk := botKey(q)
	var out []core.StationView
	for _, v := range views {
		ck := strings.TrimPrefix(botKey(v.Code), "awlr")
		if ck != "" && containsKey(qk, ck) || len(v.Name) > 3 && strings.Contains(q, botNorm(v.Name)) {
			out = append(out, v)
		}
	}
	return out
}

// containsKey: key ada di q dan tidak diikuti angka lain ("kdr1" tidak cocok dengan "kdr10").
func containsKey(q, key string) bool {
	for i := 0; ; {
		j := strings.Index(q[i:], key)
		if j < 0 {
			return false
		}
		end := i + j + len(key)
		if end == len(q) || q[end] < '0' || q[end] > '9' {
			return true
		}
		i = i + j + 1
	}
}

// ---- Pembantu kecil ----

func botNorm(s string) string {
	s = strings.ToLower(s)
	s = strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || c == '-' {
			return c
		}
		return ' '
	}, s)
	return " " + strings.Join(strings.Fields(s), " ") + " "
}

func has(q string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(q, w) {
			return true
		}
	}
	return false
}

func hasWord(q string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(q, " "+w+" ") {
			return true
		}
	}
	return false
}

func numOr(p *float64, dec int, unit string) string {
	if p == nil {
		return "belum ada data"
	}
	return fmtNum(*p, dec) + unit
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func botMode(m string) string {
	switch m {
	case "AUTO":
		return "Otomatis"
	case "REMOTE":
		return "Manual"
	case "LOCAL":
		return "Manual di panel lapangan"
	}
	return orDash(m)
}

func botMotor(m string) string {
	switch m {
	case "OPEN":
		return "sedang membuka"
	case "CLOSE":
		return "sedang menutup"
	}
	return "diam"
}

func botSignalLabel(p *float64) string {
	switch {
	case p == nil:
		return "tidak diketahui"
	case *p >= 60:
		return "kuat"
	case *p >= 30:
		return "sedang"
	}
	return "lemah"
}

func botOnline(v core.StationView, at func(time.Time) string) string {
	if v.Online {
		return "Online, " + botLastSeen(v, at)
	}
	return "OFFLINE, " + botLastSeen(v, at)
}

func botLastSeen(v core.StationView, at func(time.Time) string) string {
	if v.LastSeen == nil {
		return "belum pernah mengirim data"
	}
	return "data terakhir " + at(*v.LastSeen)
}

func botSorted(views []core.StationView, val func(core.StationView) *float64, asc bool) []core.StationView {
	out := append([]core.StationView(nil), views...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := val(out[i]), val(out[j])
		if a == nil || b == nil {
			return b == nil && a != nil
		}
		if asc {
			return *a < *b
		}
		return *a > *b
	})
	return out
}

func botList(list []core.StationView, f func(core.StationView) string) string {
	var lines []string
	for _, v := range firstN(list, 10) {
		lines = append(lines, "• "+v.Code+" "+v.Name+": "+f(v))
	}
	return strings.Join(lines, "\n")
}

func firstN[T any](s []T, n int) []T {
	if len(s) > n {
		return s[:n]
	}
	return s
}
