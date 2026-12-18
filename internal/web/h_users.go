package web

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"awlr/internal/auth"
	"awlr/internal/store"
)

// ---- Pengguna ----

func (s *Server) userList(w http.ResponseWriter, r *http.Request) {
	users, err := s.Store.ListUsers(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	counts, _ := s.Store.UserStationCounts(r.Context())
	s.render(w, r, http.StatusOK, "users.html", Page{Title: "Pengguna", Active: "pengguna",
		Data: map[string]any{"Users": users, "Counts": counts}})
}

type userForm struct {
	U        *store.User
	IsNew    bool
	IsSelf   bool
	Errors   map[string]string
	Stations []*store.Station
	Selected map[int64]bool
	Zones    []tzZone
	// SavedUsername: nama pengguna di database saat form ditampilkan ulang karena galat.
	SavedUsername string
}

// formStations membaca centang stasiun dari form pengguna.
func formStations(r *http.Request) []int64 {
	var ids []int64
	for _, v := range r.PostForm["stations"] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

func idSet(ids []int64) map[int64]bool {
	m := map[int64]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func (s *Server) renderUserForm(w http.ResponseWriter, r *http.Request, status int, f userForm) {
	if f.Errors == nil {
		f.Errors = map[string]string{}
	}
	f.Stations, _ = s.Store.ListStations(r.Context(), false)
	if f.Selected == nil {
		f.Selected = map[int64]bool{}
		if !f.IsNew && f.U != nil {
			f.Selected, _ = s.Store.UserStationIDs(r.Context(), f.U.ID)
		}
	}
	f.Zones = zones
	title := "Ubah Pengguna"
	if f.IsNew {
		title = "Tambah Pengguna"
	}
	p := Page{Title: title, Active: "pengguna", Data: f}
	if len(f.Errors) > 0 {
		p.FlashError = "Periksa kembali isian yang ditandai merah."
	}
	s.render(w, r, status, "user_form.html", p)
}

func (s *Server) userNew(w http.ResponseWriter, r *http.Request) {
	s.renderUserForm(w, r, http.StatusOK, userForm{U: &store.User{Role: store.RoleOperator, IsActive: true, Timezone: "WIB"}, IsNew: true})
}

func (s *Server) userEdit(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	u, err := s.Store.UserByID(r.Context(), id)
	if s.notFound(w, r, err) {
		return
	}
	s.renderUserForm(w, r, http.StatusOK, userForm{U: u, IsSelf: u.ID == currentUser(r).ID})
}

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,32}$`)

// checkUsername memeriksa format dan keunikan; selfID dikecualikan saat mengubah akun sendiri.
func (s *Server) checkUsername(r *http.Request, name string, selfID int64) string {
	if !usernameRe.MatchString(name) {
		return "3-32 karakter: huruf, angka, titik, - atau _."
	}
	if other, err := s.Store.UserByUsername(r.Context(), name); err == nil && other.ID != selfID {
		return "Nama pengguna sudah dipakai."
	}
	return ""
}

func (s *Server) userCreate(w http.ResponseWriter, r *http.Request) {
	u := &store.User{IsActive: true}
	errs := map[string]string{}
	u.Username = strings.TrimSpace(r.PostFormValue("username"))
	u.Name = strings.TrimSpace(r.PostFormValue("name"))
	u.Role = r.PostFormValue("role")
	if msg := s.checkUsername(r, u.Username, 0); msg != "" {
		errs["username"] = msg
	}
	if u.Name == "" || len(u.Name) > 100 {
		errs["name"] = "Nama lengkap wajib diisi."
	}
	if u.Role != store.RoleAdmin && u.Role != store.RoleOperator {
		errs["role"] = "Pilih peran."
		u.Role = store.RoleOperator
	}
	pw := r.PostFormValue("password")
	if err := auth.ValidatePassword(pw); err != nil {
		errs["password"] = err.Error()
	}
	u.Timezone = zoneOf(r.PostFormValue("timezone")).Code
	if len(errs) > 0 {
		s.renderUserForm(w, r, http.StatusUnprocessableEntity, userForm{U: u, IsNew: true, Errors: errs, Selected: idSet(formStations(r))})
		return
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	u.PasswordHash = hash
	if err := s.Store.CreateUser(r.Context(), u); err != nil {
		s.serverError(w, r, err)
		return
	}
	stations := formStations(r)
	if u.Role == store.RoleAdmin {
		stations = nil
	}
	if err := s.Store.SetUserStations(r.Context(), u.ID, stations); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "tambah_pengguna", "user", u.Username, map[string]any{"peran": u.Role, "jumlah_stasiun": len(stations)})
	redirectFlash(w, r, "/pengguna", "Pengguna "+u.Name+" berhasil ditambahkan.")
}

func (s *Server) userUpdate(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	u, err := s.Store.UserByID(r.Context(), id)
	if s.notFound(w, r, err) {
		return
	}
	self := u.ID == currentUser(r).ID
	errs := map[string]string{}
	wasActiveAdmin := u.Role == store.RoleAdmin && u.IsActive
	oldUsername := u.Username
	u.Username = strings.TrimSpace(r.PostFormValue("username"))
	if msg := s.checkUsername(r, u.Username, u.ID); msg != "" {
		errs["username"] = msg
	}
	u.Name = strings.TrimSpace(r.PostFormValue("name"))
	if u.Name == "" || len(u.Name) > 100 {
		errs["name"] = "Nama lengkap wajib diisi."
	}
	if !self {
		role := r.PostFormValue("role")
		if role == store.RoleAdmin || role == store.RoleOperator {
			u.Role = role
		}
		u.IsActive = r.PostFormValue("is_active") == "1"
	}
	if wasActiveAdmin && (u.Role != store.RoleAdmin || !u.IsActive) {
		if n, _ := s.Store.CountActiveAdmins(r.Context()); n <= 1 {
			errs["role"] = "Harus ada minimal satu Administrator aktif."
		}
	}
	pw := r.PostFormValue("password")
	if pw != "" {
		if err := auth.ValidatePassword(pw); err != nil {
			errs["password"] = err.Error()
		}
	}
	u.Timezone = zoneOf(r.PostFormValue("timezone")).Code
	if len(errs) > 0 {
		s.renderUserForm(w, r, http.StatusUnprocessableEntity, userForm{U: u, IsSelf: self, Errors: errs, Selected: idSet(formStations(r)), SavedUsername: oldUsername})
		return
	}
	if err := s.Store.UpdateUser(r.Context(), u); err != nil {
		s.serverError(w, r, err)
		return
	}
	stations := formStations(r)
	if u.Role == store.RoleAdmin {
		stations = nil
	}
	if err := s.Store.SetUserStations(r.Context(), u.ID, stations); err != nil {
		s.serverError(w, r, err)
		return
	}
	detail := map[string]any{"peran": u.Role, "aktif": u.IsActive, "reset_password": pw != "", "jumlah_stasiun": len(stations), "zona_waktu": u.Timezone}
	if u.Username != oldUsername {
		detail["nama_pengguna_lama"] = oldUsername
	}
	if pw != "" {
		hash, err := auth.HashPassword(pw)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		if err := s.Store.SetPassword(r.Context(), u.ID, hash); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	if !u.IsActive || pw != "" {
		keep := ""
		if self {
			keep, _ = r.Context().Value(keySessionHash).(string)
		}
		_ = s.Store.DeleteUserSessions(r.Context(), u.ID, keep)
	}
	s.audit(r, "ubah_pengguna", "user", u.Username, detail)
	redirectFlash(w, r, "/pengguna", "Perubahan pengguna "+u.Name+" tersimpan.")
}

func (s *Server) userDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	u, err := s.Store.UserByID(r.Context(), id)
	if s.notFound(w, r, err) {
		return
	}
	back := "/pengguna/" + strconv.FormatInt(u.ID, 10)
	fail := func(msg string) {
		setFlash(w, msg, true)
		http.Redirect(w, r, back, http.StatusSeeOther)
	}
	switch {
	case u.ID == currentUser(r).ID:
		fail("Anda tidak bisa menghapus akun sendiri.")
		return
	case strings.TrimSpace(r.PostFormValue("confirm_username")) != u.Username:
		fail("Nama pengguna konfirmasi tidak cocok. Akun tidak dihapus.")
		return
	}
	if u.Role == store.RoleAdmin && u.IsActive {
		if n, _ := s.Store.CountActiveAdmins(r.Context()); n <= 1 {
			fail("Harus ada minimal satu Administrator aktif.")
			return
		}
	}
	if err := s.Store.DeleteUser(r.Context(), u.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.forgetUserBrand(u.ID)
	s.audit(r, "hapus_pengguna", "user", u.Username, map[string]any{"nama": u.Name, "peran": u.Role})
	redirectFlash(w, r, "/pengguna", "Akun "+u.Name+" sudah dihapus.")
}
