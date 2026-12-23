// Package web berisi server HTTP, handler halaman, dan template.
package web

import (
	"awlr/internal/mqttacct"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"awlr/internal/auth"
	"awlr/internal/core"
	"awlr/internal/hub"
	"awlr/internal/store"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

const sessionCookie = "awlr_sesi"
const sessionTTL = 12 * time.Hour

type Server struct {
	Store        *store.Store
	Svc          *core.Service
	Hub          *hub.Hub
	Log          *slog.Logger
	SecureCookie bool
	DatabaseURL  string // untuk pg_dump
	BackupDir    string
	LLM          *LLM            // nil = bot tanpa AI
	MQTTAcct     *mqttacct.Files // nil = menu Akun MQTT nonaktif

	tmplMu sync.Mutex
	tmpls  map[string]*template.Template
	assetV string
	brand  brandCache
}

type ctxKey int

const (
	keyUser ctxKey = iota
	keyCSRF
	keySessionHash
)

func New(st *store.Store, svc *core.Service, h *hub.Hub, log *slog.Logger, secure bool) *Server {
	return &Server{Store: st, Svc: svc, Hub: h, Log: log, SecureCookie: secure,
		tmpls: map[string]*template.Template{}, assetV: time.Now().Format("060102150405")}
}

func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)

	static, _ := fs.Sub(staticFS, "static")
	fileServer := http.StripPrefix("/static/", http.FileServer(http.FS(static)))
	r.Get("/static/*", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=604800")
		fileServer.ServeHTTP(w, r)
	})
	r.Get("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/brand/favicon?v="+s.Brand(r.Context()).LogoV, http.StatusFound)
	})
	r.Get("/brand/logo", s.brandLogo)
	r.Get("/brand/favicon", s.brandFavicon)

	r.Group(func(r chi.Router) {
		r.Use(s.loadSession)
		r.Get("/login", s.loginPage)
		r.Post("/login", s.loginSubmit)

		r.Group(func(r chi.Router) {
			r.Use(s.requireLogin)
			r.Use(s.csrfCheck)
			r.Post("/logout", s.logout)
			r.Get("/", s.dashboard)
			r.Get("/events", s.events)
			r.Get("/monitoring", s.monitoringIndex)
			r.Get("/monitoring/{code}", s.monitoring)
			r.Get("/monitoring/{code}/ekspor", s.export)
			r.Post("/monitoring/{code}/kalibrasi", s.calibrate)
			r.Post("/monitoring/{code}/setpoint", s.gateSetpoint)
			r.Get("/alarm", s.alarms)
			r.Get("/akun", s.accountPage)
			r.Post("/akun", s.accountSubmit)
			r.Get("/pengaturan", s.settingsPage)
			r.Post("/pengaturan/identitas", s.settingsBrand)
			r.Post("/pengaturan/laporan", s.settingsReport)
			r.Post("/pengaturan/laporan/pratinjau", s.settingsReportPreview)
			r.Post("/pengaturan/laporan/bawaan", s.settingsReportReset)

			r.Get("/api/stations", s.apiStations)
			r.Get("/api/alarms/latest", s.apiLatestAlarm)
			r.Get("/api/sparklines", s.apiSparklines)
			r.Get("/api/stations/{code}/series", s.apiSeries)
			r.Get("/api/stations/{code}/history", s.apiHistory)
			r.Get("/api/stations/{code}/commands", s.apiCommands)
			r.Post("/api/stations/{code}/command", s.apiCommand)
			r.Post("/api/bot", s.apiBot)

			r.Group(func(r chi.Router) {
				r.Use(s.requireAdmin)
				r.Get("/stasiun", s.stationList)
				r.Get("/stasiun/baru", s.stationNew)
				r.Post("/stasiun/baru", s.stationCreate)
				r.Get("/stasiun/{id}", s.stationEdit)
				r.Post("/stasiun/{id}", s.stationUpdate)
				r.Post("/stasiun/{id}/hapus", s.stationDelete)
				r.Get("/pengguna", s.userList)
				r.Get("/pengguna/baru", s.userNew)
				r.Post("/pengguna/baru", s.userCreate)
				r.Get("/pengguna/{id}", s.userEdit)
				r.Post("/pengguna/{id}", s.userUpdate)
				r.Post("/pengguna/{id}/hapus", s.userDelete)
				r.Post("/pengaturan", s.settingsSubmit)
				r.Post("/pengaturan/backup", s.backupCreate)
				r.Get("/pengaturan/backup/{name}", s.backupDownload)
				r.Post("/pengaturan/topik", s.mqttPrefixSave)
				r.Post("/pengaturan/akun-mqtt/{id}", s.mqttAcctSave)
				r.Get("/log-aktivitas", s.auditPage)
			})
		})
	})
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		s.errorPage(w, r, http.StatusNotFound, "Halaman tidak ditemukan", "Alamat yang Anda buka tidak tersedia.")
	})
	return r
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// strict-origin-when-cross-origin: server tile OSM mewajibkan header Referer.
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https://tile.openstreetmap.org; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// ---- Sesi & hak akses ----

func (s *Server) loadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err == nil && c.Value != "" {
			h := auth.HashToken(c.Value)
			if u, csrf, err := s.Store.SessionUser(r.Context(), h); err == nil {
				if !u.IsAdmin() {
					if u.StationIDs, err = s.Store.UserStationIDs(r.Context(), u.ID); err != nil {
						u.StationIDs = map[int64]bool{}
					}
				}
				ctx := context.WithValue(r.Context(), keyUser, u)
				ctx = context.WithValue(ctx, keyCSRF, csrf)
				ctx = context.WithValue(ctx, keySessionHash, h)
				r = r.WithContext(ctx)
			}
		}
		next.ServeHTTP(w, r)
	})
}

func currentUser(r *http.Request) *store.User {
	u, _ := r.Context().Value(keyUser).(*store.User)
	return u
}

func csrfToken(r *http.Request) string {
	t, _ := r.Context().Value(keyCSRF).(string)
	return t
}

func isAPI(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/events" || r.Header.Get("Accept") == "application/json"
}

func (s *Server) requireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r) == nil {
			if isAPI(r) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Sesi berakhir. Silakan masuk kembali."})
				return
			}
			next := r.URL.RequestURI()
			http.Redirect(w, r, "/login?next="+url.QueryEscape(next), http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !currentUser(r).IsAdmin() {
			s.errorPage(w, r, http.StatusForbidden, "Akses ditolak", "Halaman ini hanya untuk Administrator.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// csrfCheck memastikan setiap POST membawa token CSRF milik sesi.
func (s *Server) csrfCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			tok := r.Header.Get("X-CSRF-Token")
			if tok == "" {
				tok = r.PostFormValue("_csrf")
			}
			if tok == "" || tok != csrfToken(r) {
				if isAPI(r) {
					writeJSON(w, http.StatusForbidden, map[string]string{"error": "Token keamanan tidak valid. Muat ulang halaman."})
					return
				}
				s.errorPage(w, r, http.StatusForbidden, "Permintaan ditolak", "Token keamanan tidak valid atau kedaluwarsa. Muat ulang halaman lalu coba lagi.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) audit(r *http.Request, action, entity, entityID string, detail any) {
	var uid int64
	if u := currentUser(r); u != nil {
		uid = u.ID
	}
	s.Store.Audit(r.Context(), uid, action, entity, entityID, detail, clientIP(r))
}

// ---- Render ----

type Page struct {
	Title      string
	Active     string
	User       *store.User
	CSRF       string
	Flash      string
	FlashError string
	AlarmCount int
	AssetV     string
	Brand      Brand
	Scripts    []string
	Data       any
}

func (s *Server) template(name string) (*template.Template, error) {
	s.tmplMu.Lock()
	defer s.tmplMu.Unlock()
	if t, ok := s.tmpls[name]; ok {
		return t, nil
	}
	t, err := template.New("").Funcs(funcMap).ParseFS(templateFS, "templates/layout.html", "templates/"+name)
	if err != nil {
		return nil, err
	}
	s.tmpls[name] = t
	return t, nil
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name string, p Page) {
	p.User = currentUser(r)
	p.CSRF = csrfToken(r)
	p.AssetV = s.assetV
	p.Brand = s.brandFor(r)
	if p.Flash == "" && p.FlashError == "" {
		p.Flash, p.FlashError = readFlash(w, r)
	}
	if p.User != nil {
		p.AlarmCount, _ = s.Store.CountActiveAlarmsIn(r.Context(), p.User.AccessIDs())
	}
	t, err := s.template(name)
	if err == nil {
		// Templat di cache tidak pernah dijalankan, jadi bisa di-clone untuk zona waktu pengguna.
		if t, err = t.Clone(); err == nil {
			t.Funcs(zoneFuncs(userZone(r)))
		}
	}
	if err != nil {
		s.Log.Error("template", "name", name, "err", err)
		http.Error(w, "Terjadi kesalahan tampilan", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	root := "layout"
	if p.User == nil {
		root = "bare"
	}
	if err := t.ExecuteTemplate(&buf, root, p); err != nil {
		s.Log.Error("render", "name", name, "err", err)
		http.Error(w, "Terjadi kesalahan tampilan", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (s *Server) errorPage(w http.ResponseWriter, r *http.Request, status int, title, msg string) {
	if isAPI(r) {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	s.render(w, r, status, "error.html", Page{Title: title, Data: map[string]string{"Title": title, "Message": msg}})
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.Error("kesalahan server", "path", r.URL.Path, "err", err)
	s.errorPage(w, r, http.StatusInternalServerError, "Terjadi kesalahan", "Sistem sedang mengalami gangguan. Coba lagi beberapa saat.")
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request, err error) bool {
	if errors.Is(err, store.ErrNotFound) {
		s.errorPage(w, r, http.StatusNotFound, "Data tidak ditemukan", "Data yang Anda cari tidak ada atau sudah dihapus.")
		return true
	}
	if err != nil {
		s.serverError(w, r, err)
		return true
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// ---- Pesan flash (satu kali tampil setelah redirect) ----

func setFlash(w http.ResponseWriter, msg string, isErr bool) {
	name := "awlr_flash"
	if isErr {
		name = "awlr_flash_err"
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: url.QueryEscape(msg), Path: "/", MaxAge: 30, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func readFlash(w http.ResponseWriter, r *http.Request) (string, string) {
	get := func(name string) string {
		c, err := r.Cookie(name)
		if err != nil {
			return ""
		}
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1})
		v, _ := url.QueryUnescape(c.Value)
		return v
	}
	return get("awlr_flash"), get("awlr_flash_err")
}

func redirectFlashErr(w http.ResponseWriter, r *http.Request, to, msg string) {
	setFlash(w, msg, true)
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func redirectFlash(w http.ResponseWriter, r *http.Request, to, msg string) {
	setFlash(w, msg, false)
	http.Redirect(w, r, to, http.StatusSeeOther)
}
