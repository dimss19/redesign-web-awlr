package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"awlr/internal/mqttacct"
	"awlr/internal/store"
)

// Akun MQTT alat diatur di Pengaturan > Akun & Topik MQTT. Topik akun selalu awalan/KODE-STASIUN,
// akun dibuat otomatis saat stasiun ditambah, dan password tersimpan agar bisa dilihat lagi.

const mqttBack = "/pengaturan?bagian=akun-mqtt"

type mqttRow struct {
	ID                      int64
	Name, Topic, User, Pass string
	Gate                    bool // pintu air: ada topik perintah dan setpoint
}

type mqttView struct {
	Enabled bool
	Rows    []mqttRow
	Err     string
}

func (s *Server) mqttTopic(code string) string { return s.Svc.Runtime().TopicPrefix + "/" + code }

func (s *Server) mqttView(ctx context.Context) mqttView {
	v := mqttView{Enabled: s.MQTTAcct != nil}
	sts, err := s.Store.ListStations(ctx, false)
	if err != nil {
		v.Err = err.Error()
	}
	for _, st := range sts {
		row := mqttRow{ID: st.ID, Name: st.Name, Topic: s.mqttTopic(st.Code), Gate: st.IsGate()}
		row.User, row.Pass, _ = s.Store.StationMQTT(ctx, st.ID)
		v.Rows = append(v.Rows, row)
	}
	return v
}

// checkMQTTUser: pesan kesalahan, atau "" bila user boleh dipakai stasiun ini.
func (s *Server) checkMQTTUser(ctx context.Context, user string, stationID int64) string {
	if !mqttacct.ValidUser(user) {
		return mqttacct.ErrBadUser.Error()
	}
	if user == s.Svc.Runtime().MQTTUsername {
		return "User ini dipakai server aplikasi."
	}
	if taken, err := s.Store.MQTTUserTaken(ctx, user, stationID); err == nil && taken {
		return "User ini sudah dipakai stasiun lain."
	}
	return ""
}

// syncMQTT menulis akun stasiun ke broker. User selalu kode stasiun huruf kecil;
// pw kosong = pakai password tersimpan, atau dibuat acak bila belum ada.
func (s *Server) syncMQTT(ctx context.Context, st *store.Station, pw string) error {
	if s.MQTTAcct == nil {
		return nil
	}
	oldUser, oldPw, err := s.Store.StationMQTT(ctx, st.ID)
	if err != nil {
		return err
	}
	user := strings.ToLower(st.Code)
	if msg := s.checkMQTTUser(ctx, user, st.ID); msg != "" {
		return errors.New(msg)
	}
	if pw == "" {
		pw = oldPw
	}
	if pw == "" {
		pw = mqttacct.RandomPassword()
	}
	if oldUser != "" && oldUser != user {
		if err := s.MQTTAcct.Delete(oldUser); err != nil && !errors.Is(err, mqttacct.ErrNotFound) {
			return err
		}
	}
	if err := s.MQTTAcct.Save(user, s.mqttTopic(st.Code), pw); err != nil {
		return err
	}
	return s.Store.SetStationMQTT(ctx, st.ID, user, pw)
}

// dropMQTT menghapus akun alat saat stasiun dihapus.
func (s *Server) dropMQTT(r *http.Request, user string) {
	if s.MQTTAcct == nil || user == "" {
		return
	}
	if err := s.MQTTAcct.Delete(user); err != nil && !errors.Is(err, mqttacct.ErrNotFound) {
		s.Log.Error("hapus akun MQTT", "user", user, "err", err)
	}
}

// mqttAcctSave: ubah user/password alat satu stasiun dari Pengaturan.
func (s *Server) mqttAcctSave(w http.ResponseWriter, r *http.Request) {
	if s.MQTTAcct == nil {
		redirectFlashErr(w, r, mqttBack, "Akun MQTT belum diaktifkan di server.")
		return
	}
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	st, err := s.Store.StationByID(r.Context(), id)
	if s.notFound(w, r, err) {
		return
	}
	pw := strings.TrimSpace(r.PostFormValue("password"))
	if pw == "" {
		pw = mqttacct.RandomPassword()
	} else if len(pw) < 8 || len(pw) > 64 || strings.ContainsAny(pw, " :") {
		redirectFlashErr(w, r, mqttBack, st.Name+": password 8-64 karakter, tanpa spasi atau titik dua.")
		return
	}
	if err := s.syncMQTT(r.Context(), st, pw); err != nil {
		s.Log.Error("akun MQTT", "err", err)
		redirectFlashErr(w, r, mqttBack, st.Name+": akun gagal disimpan ("+err.Error()+").")
		return
	}
	s.audit(r, "ubah_akun_mqtt", "station", st.Code, nil)
	redirectFlash(w, r, mqttBack, "Akun MQTT "+st.Name+" tersimpan.")
}

// mqttPrefixSave: ganti awalan topik; aturan akses semua akun ikut ditulis ulang.
func (s *Server) mqttPrefixSave(w http.ResponseWriter, r *http.Request) {
	rt := s.Svc.Runtime()
	old := rt.TopicPrefix
	rt.TopicPrefix = strings.Trim(strings.TrimSpace(r.PostFormValue("mqtt_prefix")), "/")
	if rt.TopicPrefix == "" || strings.ContainsAny(rt.TopicPrefix, "+# ") {
		redirectFlashErr(w, r, mqttBack, "Awalan topik wajib diisi dan tidak boleh berisi spasi, + atau #.")
		return
	}
	if rt.TopicPrefix == old {
		redirectFlash(w, r, mqttBack, "Awalan topik tidak berubah.")
		return
	}
	if err := s.Svc.ApplyRuntime(r.Context(), rt); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ubah_pengaturan", "config", "", map[string]any{"mqtt_prefix_lama": old, "mqtt_prefix": rt.TopicPrefix})
	if s.MQTTAcct != nil {
		var errs []string
		if rt.MQTTUsername != "" {
			if err := s.MQTTAcct.Save(rt.MQTTUsername, rt.TopicPrefix, ""); err != nil && !errors.Is(err, mqttacct.ErrNotFound) {
				errs = append(errs, rt.MQTTUsername+": "+err.Error())
			}
		}
		sts, _ := s.Store.ListStations(r.Context(), false)
		for _, st := range sts {
			if user, _, _ := s.Store.StationMQTT(r.Context(), st.ID); user != "" {
				if err := s.MQTTAcct.Save(user, s.mqttTopic(st.Code), ""); err != nil {
					errs = append(errs, user+": "+err.Error())
				}
			}
		}
		if len(errs) > 0 {
			redirectFlashErr(w, r, mqttBack, "Awalan tersimpan, tetapi sebagian akun gagal diperbarui: "+strings.Join(errs, "; "))
			return
		}
	}
	redirectFlash(w, r, mqttBack, "Awalan topik diganti. Ubah juga awalan topik di semua alat.")
}
