# AWLR Terraflow

Aplikasi web untuk memantau elevasi muka air stasiun AWLR dan mengendalikan pintu air otomatis lewat MQTT.

- Backend: Go (satu file biner; template, CSS, JS, font, dan migrasi database sudah tertanam di dalamnya).
- Database: PostgreSQL 16 dengan TimescaleDB (opsional; tanpa TimescaleDB tetap jalan dengan tabel biasa).
- Peta: OpenStreetMap (Leaflet). Grafik: uPlot. Tidak perlu Node.js.

## Rumus elevasi

```
Elevasi (m) = Tinggi sensor ke dasar - Jarak bacaan sensor ke muka air + Koreksi
```

Koreksi diatur dalam cm di Monitoring > Kalibrasi Sensor (contoh +10 cm atau -10 cm),
atau dihitung otomatis dari bacaan papan duga. Bila perangkat sudah mengirim elevasi
(`wl`), nilai itu dipakai lalu ditambah koreksi.

## Dipakai untuk banyak proyek

Administrator mengatur di Pengaturan:

- Identitas Operator: nama aplikasi, keterangan, dan logo (PNG/JPG maks 1 MB). Logo
  satu warna otomatis menyesuaikan mode terang/gelap. Logo tampil di header, halaman
  masuk, tab browser, dan laporan PDF.
- Format Unduhan Data: judul laporan, kolom, tanda desimal, pemisah CSV, format waktu.
  Berlaku untuk unduhan CSV, Excel, dan PDF di halaman Monitoring.

## Menjalankan di komputer lokal (Windows/Linux/macOS)

Kebutuhan: Go 1.27+ dan Docker.

```bash
# 1. Database + broker MQTT untuk pengembangan (port 5433 dan 1884)
docker compose -f docker-compose.dev.yml up -d

# 2. Konfigurasi
cp .env.example .env        # isi AWLR_ADMIN_PASSWORD

# 3. Build
go build -o bin/awlr ./cmd/awlr
go build -o bin/simulator ./cmd/simulator

# 4. (opsional) data contoh: 3 stasiun + pengguna operator/operator123
./bin/awlr demo

# 5. Jalankan server, buka http://localhost:8080
./bin/awlr

# 6. (opsional) simulator perangkat di terminal lain
./bin/simulator -backfill 48h -interval 5s
```

Di Windows gunakan `bin\awlr.exe` dan `bin\simulator.exe`.

Lupa password: `./bin/awlr reset-password <username> <password-baru>`.

## Topik MQTT

Awalan bawaan `awlr/v1/<KODE_STASIUN>/` (bisa diubah di halaman Pengaturan). Rincian payload ada di halaman Pengaturan aplikasi.

| Arah | Topik | Isi |
|---|---|---|
| Perangkat ke server | `tele` | `{"ts":..., "dist":2.10, "batt":12.8, "rssi":70, "gp":30}` (`wl` boleh menggantikan `dist`) |
| Perangkat ke server | `status` (retain + LWT) | `{"online":true}` |
| Perangkat ke server | `state` | status pintu dari PLC |
| Perangkat ke server | `cmd/ack` | balasan perintah: ACCEPTED / DONE / REJECTED / FAILED |
| Perangkat ke server | `settings/state` | setpoint yang sudah diterapkan PLC |
| Perangkat ke server | `alarm` | alarm perangkat |
| Server ke perangkat | `cmd` | OPEN, CLOSE, STOP, SET_POSITION, SET_MODE |
| Server ke perangkat | `settings/set` | setpoint AUTO dan batas bukaan |

Perintah tanpa balasan 15 detik ditandai "Tidak ada balasan".

## Pasang di VPS

1. Pasang PostgreSQL 16 (disarankan dengan TimescaleDB) dan buat database `awlr`.
2. Build untuk Linux: `GOOS=linux GOARCH=amd64 go build -o awlr ./cmd/awlr`, salin ke `/opt/awlr/` bersama file `.env`.
3. Isi `.env`: `AWLR_DATABASE_URL`, `AWLR_ADMIN_PASSWORD`, `AWLR_SECURE_COOKIE=true`, `AWLR_ADDR=127.0.0.1:8080`.
4. Layanan systemd `/etc/systemd/system/awlr.service`:

```ini
[Unit]
Description=AWLR Terraflow
After=network-online.target postgresql.service

[Service]
WorkingDirectory=/opt/awlr
ExecStart=/opt/awlr/awlr
Restart=always
User=awlr

[Install]
WantedBy=multi-user.target
```

5. HTTPS dengan Caddy (`/etc/caddy/Caddyfile`). Matikan buffering agar data realtime (SSE) langsung terkirim:

```
awlr.domainanda.id {
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
    }
}
```

6. Atur broker MQTT (alamat, username, password) dari halaman Pengaturan. Untuk broker TLS gunakan `ssl://host:8883`.

Migrasi database berjalan otomatis setiap server dinyalakan.
