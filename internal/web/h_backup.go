package web

import (
	"net/http"
	"path/filepath"

	"github.com/go-chi/chi/v5"

	"awlr/internal/backup"
)

const backupBack = "/pengaturan?bagian=backup"

// backupCreate: Administrator membuat backup database sekarang.
func (s *Server) backupCreate(w http.ResponseWriter, r *http.Request) {
	name, err := backup.Create(r.Context(), s.DatabaseURL, s.BackupDir)
	if err != nil {
		s.Log.Error("backup manual gagal", "err", err)
		redirectFlashErr(w, r, backupBack, "Backup gagal: "+err.Error())
		return
	}
	s.audit(r, "buat_backup", "backup", name, nil)
	redirectFlash(w, r, backupBack, "Backup "+name+" berhasil dibuat.")
}

// backupDownload mengirim satu berkas backup; nama divalidasi agar tidak keluar dari folder backup.
func (s *Server) backupDownload(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if !backup.ValidName(name) {
		s.errorPage(w, r, http.StatusNotFound, "Backup tidak ditemukan", "Berkas backup tidak tersedia.")
		return
	}
	path := filepath.Join(s.BackupDir, name)
	s.audit(r, "unduh_backup", "backup", name, nil)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, path)
}
