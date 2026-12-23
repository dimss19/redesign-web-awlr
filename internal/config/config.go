// Package config membaca pengaturan dari variabel lingkungan dan file .env.
package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr          string // alamat HTTP, contoh :8080
	DatabaseURL   string
	SecureCookie  bool   // true bila di belakang HTTPS
	AdminUsername string // admin awal bila tabel users kosong
	AdminPassword string
	// Nilai awal MQTT; setelah tersimpan di tabel config, nilai dari halaman Pengaturan yang dipakai.
	MQTTURL                     string
	MQTTUsername                string
	MQTTPassword                string
	BackupDir                   string // folder backup database harian
	LLMKey                      string // API key OpenRouter; kosong = bot hanya kata kunci
	MQTTPasswdFile, MQTTACLFile string // file mosquitto untuk menu Akun MQTT; kosong = menu nonaktif
	LLMModel                    string
}

// LoadDotEnv mengisi variabel lingkungan dari file (bila ada) tanpa menimpa yang sudah diset.
func LoadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
}

func Load() Config {
	return Config{
		Addr:           env("AWLR_ADDR", ":8080"),
		DatabaseURL:    env("AWLR_DATABASE_URL", "postgres://awlr:awlr@localhost:5433/awlr?sslmode=disable"),
		SecureCookie:   envBool("AWLR_SECURE_COOKIE", false),
		AdminUsername:  env("AWLR_ADMIN_USERNAME", "admin"),
		AdminPassword:  env("AWLR_ADMIN_PASSWORD", ""),
		MQTTURL:        env("AWLR_MQTT_URL", "tcp://localhost:1884"),
		MQTTUsername:   env("AWLR_MQTT_USERNAME", ""),
		MQTTPassword:   env("AWLR_MQTT_PASSWORD", ""),
		BackupDir:      env("AWLR_BACKUP_DIR", "backup"),
		LLMKey:         os.Getenv("AWLR_LLM_KEY"),
		MQTTPasswdFile: os.Getenv("AWLR_MQTT_PASSWD_FILE"),
		MQTTACLFile:    os.Getenv("AWLR_MQTT_ACL_FILE"),
		LLMModel:       env("AWLR_LLM_MODEL", "nvidia/nemotron-3.5-lightning:free"),
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	if v := os.Getenv(k); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return def
}
