// Program utama web AWLR.
//
//	awlr                 menjalankan server (migrasi otomatis)
//	awlr demo            mengisi stasiun dan operator contoh untuk uji coba
//	awlr reset-password <username> <password-baru>
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"awlr/internal/auth"
	"awlr/internal/backup"
	"awlr/internal/config"
	"awlr/internal/core"
	"awlr/internal/db"
	"awlr/internal/hub"
	"awlr/internal/mqttacct"
	"awlr/internal/store"
	"awlr/internal/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	config.LoadDotEnv(".env")
	cfg := config.Load()
	if err := run(log, cfg, os.Args[1:]); err != nil {
		log.Error("berhenti", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, cfg config.Config, args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(pool); err != nil {
		return fmt.Errorf("migrasi database gagal: %w", err)
	}
	st := store.New(pool)
	if err := ensureAdmin(ctx, log, st, cfg); err != nil {
		return err
	}

	if len(args) > 0 {
		switch args[0] {
		case "demo":
			return seedDemo(ctx, st)
		case "reset-password":
			if len(args) != 3 {
				return errors.New("pemakaian: awlr reset-password <username> <password-baru>")
			}
			return resetPassword(ctx, st, args[1], args[2])
		default:
			return fmt.Errorf("perintah tidak dikenal: %s", args[0])
		}
	}

	h := hub.New()
	svc, err := core.NewService(st, h, log, core.Runtime{
		MQTTURL: cfg.MQTTURL, MQTTUsername: cfg.MQTTUsername, MQTTPassword: cfg.MQTTPassword,
		TopicPrefix: "awlr/v1", StaleSeconds: 60,
	})
	if err != nil {
		return err
	}
	svc.Start(ctx)
	defer svc.Stop()

	go backup.Nightly(ctx, log, cfg.DatabaseURL, cfg.BackupDir)
	ws := web.New(st, svc, h, log, cfg.SecureCookie)
	ws.DatabaseURL, ws.BackupDir = cfg.DatabaseURL, cfg.BackupDir
	ws.LLM = web.NewLLM(cfg.LLMKey, cfg.LLMModel)
	if cfg.MQTTPasswdFile != "" && cfg.MQTTACLFile != "" {
		ws.MQTTAcct = &mqttacct.Files{Passwd: cfg.MQTTPasswdFile, ACL: cfg.MQTTACLFile}
	}
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           ws.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("server berjalan", "alamat", cfg.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ensureAdmin membuat Administrator pertama bila belum ada Administrator aktif sama sekali.
func ensureAdmin(ctx context.Context, log *slog.Logger, st *store.Store, cfg config.Config) error {
	n, err := st.CountActiveAdmins(ctx)
	if err != nil || n > 0 {
		return err
	}
	if _, err := st.UserByUsername(ctx, cfg.AdminUsername); err == nil {
		log.Warn("tidak ada Administrator aktif; nama pengguna untuk admin awal sudah dipakai. Gunakan: awlr reset-password", "username", cfg.AdminUsername)
		return nil
	}
	pw := cfg.AdminPassword
	generated := false
	if pw == "" {
		pw = auth.RandomToken()[:14]
		generated = true
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	u := &store.User{Username: cfg.AdminUsername, Name: "Administrator", Role: store.RoleAdmin, IsActive: true, PasswordHash: hash}
	if err := st.CreateUser(ctx, u); err != nil {
		return err
	}
	if generated {
		log.Warn("Administrator pertama dibuat. CATAT password ini lalu segera ganti dari menu Akun Saya.",
			"username", u.Username, "password", pw)
	} else {
		log.Info("Administrator pertama dibuat dari AWLR_ADMIN_USERNAME / AWLR_ADMIN_PASSWORD", "username", u.Username)
	}
	return nil
}

func resetPassword(ctx context.Context, st *store.Store, username, pw string) error {
	if err := auth.ValidatePassword(pw); err != nil {
		return err
	}
	u, err := st.UserByUsername(ctx, username)
	if err != nil {
		return fmt.Errorf("pengguna %q tidak ditemukan", username)
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := st.SetPassword(ctx, u.ID, hash); err != nil {
		return err
	}
	fmt.Println("Password", username, "berhasil diganti.")
	return nil
}

func seedDemo(ctx context.Context, st *store.Store) error {
	f := func(v float64) *float64 { return &v }
	stations := []store.Station{
		{Code: "AWLR-KDR-01", Name: "AWLR Siman 2", Kind: store.KindAWLR, Location: "Saluran Siman, Kediri",
			Latitude: -7.7856, Longitude: 112.0383, SensorHeight: 5, AlertEnabled: true,
			WaspadaLevel: f(2.5), WaspadaOn: true, SiagaLevel: f(3), SiagaOn: true, AwasLevel: f(3.5), AwasOn: true,
			GateMax: 100, IsActive: true},
		{Code: "AWLR-KDR-02", Name: "AWLR Siman 3", Kind: store.KindAWLR, Location: "Hilir Siman, Kediri",
			Latitude: -7.8031, Longitude: 112.0512, SensorHeight: 4.5, AlertEnabled: true,
			WaspadaLevel: f(2.2), WaspadaOn: true, SiagaLevel: f(2.8), SiagaOn: true, AwasOn: false, GateMax: 100, IsActive: true},
		{Code: "AWLR-KDR-03", Name: "Contoh Pintu Air (demo)", Kind: store.KindGate, Location: "Data contoh untuk mencoba kendali pintu",
			Latitude: -7.8312, Longitude: 112.0204, SensorHeight: 3.8, AlertEnabled: true,
			WaspadaLevel: f(2.2), WaspadaOn: true, SiagaLevel: f(2.6), SiagaOn: true, AwasLevel: f(3), AwasOn: true,
			AutoSPHigh: f(2.4), AutoSPLow: f(1.4), GateMin: 0, GateMax: 100, IsActive: true},
	}
	for i := range stations {
		s := &stations[i]
		if _, err := st.StationByCode(ctx, s.Code); err == nil {
			continue
		}
		if err := st.CreateStation(ctx, s); err != nil {
			return err
		}
		fmt.Println("Stasiun dibuat:", s.Code, "-", s.Name)
	}
	if _, err := st.UserByUsername(ctx, "operator"); err != nil {
		hash, _ := auth.HashPassword("operator123")
		if err := st.CreateUser(ctx, &store.User{Username: "operator", Name: "Operator Lapangan", Role: store.RoleOperator, IsActive: true, PasswordHash: hash}); err != nil {
			return err
		}
		fmt.Println("Pengguna dibuat: operator / operator123")
		// Contoh pembatasan: operator hanya memegang dua stasiun.
		if op, err := st.UserByUsername(ctx, "operator"); err == nil {
			var ids []int64
			for _, code := range []string{"AWLR-KDR-01", "AWLR-KDR-03"} {
				if s, err := st.StationByCode(ctx, code); err == nil {
					ids = append(ids, s.ID)
				}
			}
			if err := st.SetUserStations(ctx, op.ID, ids); err != nil {
				return err
			}
			fmt.Println("Operator ditugaskan ke AWLR-KDR-01 dan AWLR-KDR-03")
		}
	}
	fmt.Println("Selesai. Jalankan simulator: go run ./cmd/simulator")
	return nil
}
