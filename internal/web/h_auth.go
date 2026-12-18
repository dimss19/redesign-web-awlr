package web

import (
	"net/http"
	"strings"
	"time"

	"awlr/internal/auth"
)

type loginData struct {
	Username string
	Next     string
	Error    string
}

func safeNext(n string) string {
	if !strings.HasPrefix(n, "/") || strings.HasPrefix(n, "//") || strings.HasPrefix(n, "/\\") {
		return "/"
	}
	return n
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, "login.html", Page{Title: "Masuk", Data: loginData{Next: safeNext(r.URL.Query().Get("next"))}})
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := r.PostFormValue("password")
	next := safeNext(r.PostFormValue("next"))
	fail := func(msg string) {
		s.render(w, r, http.StatusUnauthorized, "login.html", Page{Title: "Masuk", Data: loginData{Username: username, Next: next, Error: msg}})
	}
	if username == "" || password == "" {
		fail("Isi nama pengguna dan password.")
		return
	}
	u, err := s.Store.UserByUsername(r.Context(), username)
	if err != nil || !u.IsActive {
		auth.CheckPassword(password, "$argon2id$v=19$m=65536,t=2,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA") // samakan waktu respons
		fail("Nama pengguna atau password salah.")
		return
	}
	if u.LockedUntil != nil && u.LockedUntil.After(time.Now()) {
		fail("Akun dikunci sementara karena 5 kali salah password. Coba lagi setelah " + u.LockedUntil.In(zoneOf(u.Timezone).Loc).Format("15.04") + " " + zoneOf(u.Timezone).Code + ".")
		return
	}
	if !auth.CheckPassword(password, u.PasswordHash) {
		_ = s.Store.LoginFailed(r.Context(), u.ID)
		s.Store.Audit(r.Context(), u.ID, "login_gagal", "user", u.Username, nil, clientIP(r))
		fail("Nama pengguna atau password salah.")
		return
	}
	tok := auth.RandomToken()
	if err := s.Store.CreateSession(r.Context(), auth.HashToken(tok), u.ID, auth.RandomToken(), time.Now().Add(sessionTTL)); err != nil {
		s.serverError(w, r, err)
		return
	}
	_ = s.Store.LoginSucceeded(r.Context(), u.ID)
	s.Store.Audit(r.Context(), u.ID, "login", "user", u.Username, nil, clientIP(r))
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: tok, Path: "/", HttpOnly: true, Secure: s.SecureCookie,
		SameSite: http.SameSiteLaxMode, Expires: time.Now().Add(sessionTTL)})
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if h, ok := r.Context().Value(keySessionHash).(string); ok {
		_ = s.Store.DeleteSession(r.Context(), h)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) accountPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "account.html", Page{Title: "Akun Saya", Active: "akun"})
}

func (s *Server) accountSubmit(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	cur, pw, pw2 := r.PostFormValue("current"), r.PostFormValue("password"), r.PostFormValue("password2")
	fail := func(msg string) {
		s.render(w, r, http.StatusUnprocessableEntity, "account.html", Page{Title: "Akun Saya", Active: "akun", FlashError: msg})
	}
	if !auth.CheckPassword(cur, u.PasswordHash) {
		fail("Password saat ini salah.")
		return
	}
	if err := auth.ValidatePassword(pw); err != nil {
		fail(err.Error())
		return
	}
	if pw != pw2 {
		fail("Konfirmasi password baru tidak sama.")
		return
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.Store.SetPassword(r.Context(), u.ID, hash); err != nil {
		s.serverError(w, r, err)
		return
	}
	keep, _ := r.Context().Value(keySessionHash).(string)
	_ = s.Store.DeleteUserSessions(r.Context(), u.ID, keep)
	s.audit(r, "ubah_password_sendiri", "user", u.Username, nil)
	redirectFlash(w, r, "/akun", "Password berhasil diubah. Sesi di perangkat lain sudah dikeluarkan.")
}
