package web

import (
	"net/http"
	"strconv"

	"awlr/internal/store"
)

// ---- Log aktivitas ----

var actionLabels = map[string]string{
	"login": "Masuk", "login_gagal": "Gagal masuk", "ubah_password_sendiri": "Ubah password sendiri",
	"kalibrasi": "Kalibrasi sensor", "perintah_pintu": "Perintah pintu", "ekspor_riwayat": "Ekspor riwayat",
	"tambah_stasiun": "Tambah stasiun", "ubah_stasiun": "Ubah stasiun", "ubah_setpoint": "Ubah setpoint pintu", "ubah_format_laporan": "Ubah format laporan", "hapus_stasiun": "Hapus stasiun", "hapus_pengguna": "Hapus pengguna",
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
