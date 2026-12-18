# PRD Smart Irrigation System v2

Versi draf: 16 Desember 2026

## Ringkasan produk

Smart Irrigation System v2 adalah aplikasi web SCADA ringan untuk memantau dan mengendalikan pintu air irigasi (gate station) dari jarak jauh. Versi 2 mereplikasi seluruh 10 modul prototype v1.0 di smart-irrigation.teknoklop.com, mengganti tampilan, dan menambahkan jalur data dua arah ke PLC lewat MQTT sehingga perintah dari web benar-benar dieksekusi di lapangan.

**Konteks lapangan (dari prototype):** 3 gate station (ST-IRG-001 AWLR Siman 2, ST-IRG-002 AWLR Siman 3, ST-IRG-003 Saluran Selatan A) di area Kediri. Tiap station berisi sensor level radar, aktuator pintu bermotor, inverter Delta ME300, PLC Flexem FL7, gateway Flexem FBox 4G, dan RTCU dengan baterai.

### Tujuan

1. Data proses tiap station tampil di web dengan jeda maksimal 10 detik (polling interval prototype = 10 s).
2. Perintah OPEN / CLOSE / STOP / Set Position / ganti mode dari web sampai ke PLC dan dikonfirmasi (ACK) dalam ≤ 5 detik saat link 4G normal.
3. Setpoint AUTO (level high/low, bukaan min/max, kecepatan, timeout) dapat diubah dari web dan dibaca balik dari PLC.
4. Alarm terdeteksi, dicatat, dapat di-acknowledge, dan dikirim via email.
5. Seluruh aksi kendali tercatat di audit log dengan user, waktu, nilai lama dan baru.

### Di luar ruang lingkup v2

- Program ladder PLC dan parameter inverter (PRD hanya menetapkan kontrak register yang harus dipenuhi programmer PLC).
- Aplikasi mobile native (web dibuat responsif).
- Pemodelan hidrologi atau prediksi debit.

### Istilah

| Istilah | Arti |
| --- | --- |
| Gate Station | Satu lokasi pintu air beserta panel kontrolnya |
| AWLR | Automatic Water Level Recorder, sensor level air |
| VFD / Inverter | Delta ME300 yang memutar motor pintu |
| RTCU | Remote Terminal Control Unit; sumber data baterai, suhu, sinyal |
| FBox | Gateway 4G Flexem yang menjembatani PLC ke internet/MQTT |
| Mode AUTO | Bukaan pintu diatur logika setpoint di PLC |
| Mode REMOTE | Pintu digerakkan perintah dari web |
| Mode LOCAL | Pintu digerakkan dari panel/selector di lapangan; web hanya memantau |
| Interlock | Syarat keselamatan di PLC yang boleh menolak perintah |

## Arsitektur sistem

Data mengalir dua arah lewat satu broker MQTT: telemetry naik dari PLC tiap 10 s, perintah turun dari backend dan selalu divalidasi ulang oleh PLC.

Prinsip: PLC memutuskan; web dan cloud hanya meminta lewat MQTT.

```mermaid
flowchart TB
  WEB["Web app (browser)<br/>React · 10 halaman · 3 role"]
  subgraph CLOUD["Cloud / server"]
    DB["Database<br/>PostgreSQL + TimescaleDB<br/>devices, telemetry, alarms, commands, audit"]
    BE["Backend API<br/>REST /api + WebSocket<br/>Alarm engine + audit log<br/>Cek role, mode, online"]
    BR["MQTT broker<br/>EMQX / Mosquitto<br/>TLS 8883, ACL per station<br/>LWT = status online"]
  end
  subgraph FIELD["Gate station x3 (ST-IRG-001 s.d. 003)"]
    FBOX["FBox 4G gateway<br/>JSON MQTT <-> register<br/>client id si-ST-IRG-00x"]
    PLC["PLC Flexem FL7<br/>Logika AUTO + interlock<br/>Register 40001-40302"]
    VFD["Delta ME300 (VFD)<br/>Modbus RTU slave 1<br/>Register 2000H-220EH"]
    MOTOR["Motor pintu air<br/>Forward = buka, Reverse = tutup"]
    IO["Sensor dan I/O<br/>Radar level 4-20 mA<br/>Limit, posisi pintu, E-stop"]
    RTCU["RTCU<br/>Baterai, suhu, sinyal"]
  end
  WEB <-->|HTTPS REST + WSS| BE
  DB <--> BE
  BE <--> BR
  BR <-->|4G MQTT TLS: tele, state, cmd, ack| FBOX
  FBOX <-->|Ethernet / RS485| PLC
  PLC <-->|RS485 Modbus RTU| VFD
  VFD --> MOTOR
  IO --> PLC
  RTCU -.->|jalur belum pasti| FBOX
```

Garis putus-putus RTCU menandai jalur data yang belum pasti (lihat Pertanyaan terbuka). Browser tidak pernah bicara langsung ke broker; semua perintah lewat backend agar tercatat di audit log.

## Peran pengguna dan hak akses

Prototype memiliki 3 role (Admin, Operator, Viewer). V2 mempertahankannya dan merinci "Limited" untuk Operator.

| Kemampuan | Admin | Operator | Viewer |
| --- | --- | --- | --- |
| Lihat Dashboard, Station, Inverter, Trend, Alarm, Report | Ya | Ya | Ya |
| Kirim OPEN / CLOSE / STOP / Set Position | Ya | Ya | Tidak |
| Ganti mode AUTO / REMOTE (LOCAL hanya dari lapangan) | Ya | Ya | Tidak |
| Acknowledge alarm | Ya | Ya | Tidak |
| Ubah setpoint AUTO | Ya | Hanya dalam rentang aman yang ditetapkan Admin | Tidak |
| Ubah System Configuration | Ya | Tidak | Tidak |
| Kelola user (tambah, ubah role, nonaktifkan) | Ya | Tidak | Tidak |
| Export CSV / Generate Report | Ya | Ya | Ya |
| Lihat audit log | Ya | Hanya aksi sendiri | Tidak |

**Autentikasi (dari bundle prototype):** login email + password, registrasi, dan OTP (request, verify, resend), logout, dan endpoint `me`. V2: JWT access token 15 menit + refresh token httpOnly cookie 7 hari; OTP wajib untuk Admin dan untuk konfirmasi perintah kendali bila diaktifkan di Config.

**Data user yang ditampilkan:** nama, email, role, status (Active/Inactive), last login, tanggal terdaftar, aksi (edit, nonaktifkan, reset password).

## Kebutuhan fungsional per halaman

Semua 10 halaman prototype direplikasi. Kode FR dipakai untuk rencana uji. Semua waktu memakai WIB (Asia/Jakarta, UTC+7).

### Shell aplikasi (semua halaman)

- FR-00.1 Sidebar: Main Menu (Dashboard, Station Monitoring, Remote Control, Auto Control Setting, Inverter Monitoring, Historical Trend, Alarm & Events, Reports) dan System (User Management, Configuration), kartu user + Logout.
- FR-00.2 Topbar: indikator SYSTEM ONLINE (status koneksi WebSocket/MQTT backend), jam live WIB, toggle tema terang/gelap, lonceng alarm dengan badge jumlah alarm aktif (klik → Alarm & Events), tanggal, menu user.
- FR-00.3 Footer: nama sistem dan versi.
- FR-00.4 Menu disembunyikan sesuai role (User Management dan Configuration hanya Admin).

### 1. Dashboard (`/`)

- FR-01.1 Filter wilayah: Semua, Utara, Selatan, Timur, Barat.
- FR-01.2 Empat KPI: Total Gate Station, Station Online (+ % availability), Station Offline, Active Alarms.
- FR-01.3 Kartu per station: nama, kode, lokasi AWLR, koordinat, badge ONLINE/OFFLINE, Water Level + bar terhadap SP Low/SP High, Gate Position %, Speed Hz, Battery V, Signal %, status Alarm, Mode, timestamp terakhir; tanda ⚠ Offline bila basi. Klik kartu → Station Monitoring station itu.
- FR-01.4 Grafik Water Level + Gate Position 24 jam untuk station terpilih.
- FR-01.5 Recent Events (8 terakhir) + tautan "Lihat semua".
- FR-01.6 Tombol Refresh; data juga diperbarui otomatis lewat WebSocket.

### 2. Station Monitoring (`/stations`)

- FR-02.1 Tab per station dengan badge status, info koordinat, timestamp, umur data ("16s ago"), mode aktif.
- FR-02.2 Skematik saluran animatif: aliran hulu → hilir, sensor radar dengan nilai level, pintu yang naik-turun sesuai posisi aktual, skala 0–350 cm, label mode. Bertanda "ilustratif, tidak berskala".
- FR-02.3 Empat tile: Water Level, Gate Position, Gate Movement (OPEN/CLOSE/STOP), Gate Status (OPEN/CLOSED/MOVING/FAULT).
- FR-02.4 Panel Operating Mode + Gate Command yang sama dengan Remote Control (komponen dipakai ulang).
- FR-02.5 Live Process Values: Location, Water Level raw, Level Offset, Water Level corrected, High/Low SP, Gate Position, Gate Status, Actual Speed, Motor Current, DC Bus Voltage, Flexem/IGBT Temp, Battery, RTCU Temp, Signal, Inverter Warning, status PLC (CONNECTED), Station Status.
- FR-02.6 Gate & Communication Status: Operating Mode, Motor Command, Gate Status, PLC Model, Last Cmd + status, Open Limit, Close Limit.

### 3. Remote Control (`/control`)

- FR-03.1 Pilih station; selector mode AUTO / REMOTE / LOCAL. LOCAL hanya ditampilkan (read-only), karena dipilih dari selector fisik.
- FR-03.2 Status: Station Status, Current Mode, PLC Interlock (READY/BLOCKED + alasan), Gate Position, Motor Status, Last Update.
- FR-03.3 Gate Command: input Target Position 0–100 % + Set, tombol OPEN, CLOSE, STOP. Tombol aktif hanya bila mode REMOTE, station ONLINE, interlock READY, dan role mengizinkan. STOP selalu aktif saat motor bergerak.
- FR-03.4 Dialog konfirmasi sebelum OPEN/CLOSE/Set (STOP tanpa konfirmasi).
- FR-03.5 Command & Interlock Status: Last Command, Command Status (SENT → ACK → EXECUTING → DONE, atau REJECTED/TIMEOUT dengan kode), Open Limit, Close Limit.
- FR-03.6 Perintah dikirim lewat backend → MQTT (bagian MQTT), bukan langsung dari browser.

### 4. Auto Control Setting (`/auto`)

- FR-04.1 Pilih station; form dengan rentang validasi berikut (diambil dari prototype):

| Parameter | Satuan | Min | Max | Default prototype |
| --- | --- | --- | --- | --- |
| High Level Setpoint | m | 0 | 1000 | 300.00 |
| Low Level Setpoint | m | 0 | 1000 | 200.00 |
| Level Offset | m | -100 | 100 | 0.00 |
| Maximum Gate Opening | % | 0 | 100 | 100.00 |
| Minimum Gate Opening | % | 0 | 100 | 0.00 |
| Opening Speed | Hz | 0 | 60 | 30.00 |
| Closing Speed | Hz | 0 | 60 | 25.00 |
| Opening Timeout | s | 0 | 300 | 60 |
| Closing Timeout | s | 0 | 300 | 60 |

- FR-04.2 Validasi silang: Low < High; Min opening < Max opening.
- FR-04.3 Save mengirim setpoint ke PLC, lalu menampilkan nilai yang dibaca balik (readback). Bila readback berbeda, tampil peringatan "belum diterapkan PLC".
- FR-04.4 Setiap perubahan masuk audit log (nilai lama dan baru). Badge "ENGINEERING SETUP".

### 5. Inverter Monitoring (`/inverter`)

- FR-05.1 Tab per station, badge status, Refresh.
- FR-05.2 Delapan tile: Actual Speed (Hz), Output Current (A), DC Bus Voltage (V), Flexem Temp (°C), RTCU Temp (°C), Battery Voltage (V), Signal Strength (%), Gate Position (%).
- FR-05.3 Waktu data terakhir + umur data.
- FR-05.4 Tabel Drive Monitor Register Map: Register, Parameter, Value live, Sumber kolom, Status (Normal/Warning/Fault). Isi mengikuti bagian Register Map.

### 6. Historical Trend (`/history`)

- FR-06.1 Pilih station; rentang 1 jam, 6 jam, 24 jam, 3, 7, 14, 30 hari, atau Range Tanggal.
- FR-06.2 Enam grafik: Water Level, Gate Position, Motor Current, Motor Frequency, Flexem Temperature, Battery & Signal (dua sumbu Y). Tampilkan jumlah data point.
- FR-06.3 Downsampling otomatis: ≤ 24 jam data mentah; > 24 jam rata-rata per 5 menit; > 7 hari per 1 jam.
- FR-06.4 Export CSV untuk rentang yang dipilih.

### 7. Alarm & Events (`/alarms`)

- FR-07.1 Daftar Active Alarms: station, pesan, severity (CRITICAL/WARNING/INFO), waktu, tombol Acknowledge; tombol Acknowledge All (n).
- FR-07.2 Event History: Waktu, Station, Event, Severity, Status (Active/Acknowledged/Cleared/Logged), dengan filter dan paginasi.
- FR-07.3 Alarm yang sudah normal otomatis menghasilkan event "Alarm cleared".
- FR-07.4 Notifikasi email ke alamat di Configuration untuk severity CRITICAL dan WARNING.

### 8. Reports (`/reports`)

- FR-08.1 Input: Station (All/per station), Period (Harian/Mingguan/Bulanan), Dari dan Sampai (opsional).
- FR-08.2 Isi laporan: min/max/rata-rata water level, rata-rata gate position, current, speed, voltage, suhu, baterai, sinyal; jumlah record; record pertama/terakhir; jumlah alarm; availability %.
- FR-08.3 Export PDF dan CSV.

### 9. User Management (`/users`)

- FR-09.1 Matriks Role & Permissions (bagian Peran pengguna).
- FR-09.2 Tabel user dan CRUD; tidak bisa menonaktifkan Admin terakhir.

### 10. Configuration (`/config`)

- FR-10.1 Form: Alarm Notification Email, PLC–VFD Communication (Modbus RTU / RS485), Data Polling Interval (s), Inverter Model, PLC Model, Remote Gateway, Telemetry Method, Time Zone; Simpan.
- FR-10.2 Panel System Information: PLC Flexem FL7, Inverter Delta ME300, Link Modbus RTU/RS485, Gateway FBox 4G, Telemetry Ethernet/4G, Asia/Jakarta, polling 10 s, API v1.0.0.
- FR-10.3 Tambahan v2: pengaturan broker MQTT (host, port, TLS), daftar station (tambah station baru, kode, wilayah, koordinat, Modbus slave ID), batas stale data, dan rentang aman setpoint per station.

## Model data

Nama kolom di bawah diambil dari field yang dipakai prototype (terbaca di bundle JS), supaya frontend baru tetap kompatibel. Disarankan PostgreSQL + ekstensi TimescaleDB untuk tabel deret waktu.

### `stations` (master)

| Kolom | Tipe | Keterangan |
| --- | --- | --- |
| id | serial PK |  |
| station\_code | varchar(16) unik | ST-IRG-001 …; juga dipakai di topik MQTT |
| station\_name | varchar | Gate Station 01 |
| location\_name | varchar | AWLR Siman 2, KEDIRI 1 |
| region | enum utara/selatan/timur/barat | filter Dashboard |
| latitude, longitude | numeric(9,5) |  |
| plc\_model, inverter\_model, remote\_gateway | varchar | default Flexem FL7, Delta ME300, FBox 4G |
| vfd\_slave\_id | smallint | alamat Modbus RTU ME300 (default 1) |
| is\_active | bool |  |

### `devices` (snapshot terakhir per station, 1 baris per station)

| Kolom | Tipe | Satuan | Asal |
| --- | --- | --- | --- |
| station\_id | FK |  |  |
| water\_level | real | m | PLC, sensor radar (raw) |
| level\_offset | real | m | setpoint |
| gate\_position | real | % | PLC, encoder/potensiometer pintu |
| gate\_status | enum OPEN/CLOSED/MOVING/STOPPED/FAULT |  | PLC |
| motor\_command | enum OPEN/CLOSE/STOP |  | PLC |
| operating\_mode | enum AUTO/REMOTE/LOCAL |  | PLC |
| actual\_speed / output\_frequency | real | Hz | VFD 2202H |
| output\_current | real | A | VFD 2200H |
| dc\_bus\_voltage | real | V | VFD 2203H |
| output\_power | real | kW | VFD 2206H atau I×V/1000 |
| igbt\_temperature / flexem\_temp | real | °C | VFD 220EH atau sensor panel |
| inverter\_warning | smallint | kode | VFD 2100H |
| batt\_voltage | real | V | RTCU |
| rtcu\_temp | real | °C | RTCU |
| signal\_strength | real | % | FBox (RSSI) |
| plc\_connected | bool |  | heartbeat PLC |
| open\_limit, close\_limit | bool |  | limit switch |
| interlock\_ok, interlock\_code | bool, smallint |  | PLC |
| is\_online, computed\_status | bool, enum |  | backend (umur data) |
| recorded\_at | timestamptz |  | waktu dari PLC/FBox |

### Tabel lain

| Tabel | Kolom utama |
| --- | --- |
| `telemetry` (hypertable) | station\_id, recorded\_at + seluruh kolom numerik `devices`; retensi mentah 90 hari, agregat 5 menit & 1 jam disimpan 2 tahun |
| `station_settings` | station\_id, high\_level\_setpoint, low\_level\_setpoint, level\_offset, max\_gate\_opening, min\_gate\_opening, opening\_speed, closing\_speed, opening\_timeout, closing\_timeout, safe\_min/safe\_max per parameter, desired\_at, applied\_at (readback), updated\_by |
| `commands` | id (uuid = cmd\_id MQTT), station\_id, command (OPEN/CLOSE/STOP/SET\_POSITION/SET\_MODE/WRITE\_SETTINGS/ACK\_FAULT), set\_position / target\_position, requested\_by, sent\_at, ack\_at, done\_at, status, result\_code |
| `alarms` | id, station\_id, alarm\_code, severity, message, value, setpoint, triggered\_at, acknowledged\_by, acknowledged\_at, cleared\_at, is\_active |
| `events` | id, station\_id, occurred\_at, event, severity, status |
| `users` | id, name, email, password\_hash, role, is\_active, last\_login, created\_at |
| `otp_codes` | user\_id, code\_hash, expires\_at, attempts |
| `config` | config\_key, config\_value (alarm\_email, comm\_protocol, polling\_interval, inverter\_model, plc\_model, remote\_gateway, telemetry\_method, timezone, mqtt\_\*) |
| `audit_log` | id, user\_id, action, entity, entity\_id, old\_value jsonb, new\_value jsonb, ip, created\_at |

## REST API dan WebSocket

Daftar endpoint di bawah sama dengan yang dipanggil prototype (prefix `/api`, respons `{success, data, message}`, 401 "No token provided" bila tanpa token). Endpoint bertanda **v2** adalah tambahan.

| Metode | Endpoint | Fungsi | Role minimal |
| --- | --- | --- | --- |
| POST | /auth/login | Login email + password | publik |
| POST | /auth/register | Registrasi (perlu approval Admin) | publik |
| POST | /auth/request-otp, /auth/verify-otp, /auth/resend-otp | OTP | publik |
| POST | /auth/logout | Logout | semua |
| GET | /auth/me | Profil + role | semua |
| GET | /stations | Daftar station + snapshot `devices` | Viewer |
| GET | /stations/summary | KPI Dashboard (total, online, offline, active\_alarms) | Viewer |
| GET | /stations/:id | Detail station | Viewer |
| GET | /stations/:id/live | Snapshot live + age\_seconds | Viewer |
| GET | /stations/:id/inverter | Nilai register map inverter | Viewer |
| GET | /stations/:id/trend?range=24h&from=&to= | Deret waktu (sudah di-downsample) | Viewer |
| GET / PUT | /stations/:id/settings | Baca / tulis setpoint AUTO | Viewer / Operator |
| POST | /stations/:id/command | Kirim perintah, body `{command, value?}`; balas `cmd_id` | Operator |
| GET | /stations/:id/commands **v2** | Riwayat perintah | Operator |
| GET | /alarms/active | Alarm aktif | Viewer |
| GET | /alarms | Riwayat alarm (filter, paginasi) | Viewer |
| POST | /alarms/:id/acknowledge | Acknowledge satu | Operator |
| POST | /alarms/acknowledge-all | Acknowledge semua | Operator |
| GET | /events/recent, /events | Event log | Viewer |
| GET / POST / PUT / DELETE | /users, /users/:id | Kelola user | Admin |
| GET / PUT | /config | Konfigurasi sistem | Admin (PUT) |
| GET | /config/report | Generate report (station, period, from, to, format) | Viewer |
| GET | /export/csv **v2** | Export trend | Viewer |
| GET | /audit **v2** | Audit log | Admin |

### WebSocket (v2)

Prototype memakai polling. V2 menambah kanal `wss://<host>/ws` (Socket.IO atau WS biasa) dengan JWT saat handshake. Server mendorong event berikut, sehingga frontend tidak perlu polling:

| Event | Isi | Pemicu |
| --- | --- | --- |
| `station.telemetry` | snapshot `devices` satu station | tiap pesan MQTT telemetry |
| `station.status` | online/offline | LWT / stale timeout |
| `command.update` | cmd\_id, status, result\_code | ACK / hasil dari PLC |
| `alarm.new`, `alarm.ack`, `alarm.clear` | objek alarm | alarm engine |
| `settings.applied` | readback setpoint | pesan settings dari PLC |

## Spesifikasi MQTT

Setiap gate station adalah satu klien MQTT (FBox 4G) yang terhubung ke satu broker milik proyek (EMQX atau Mosquitto) lewat TLS port 8883. Backend adalah klien kedua yang subscribe telemetry dan publish perintah. Browser tidak pernah terhubung langsung ke broker.

### Koneksi

| Item | Nilai |
| --- | --- |
| Protokol | MQTT 3.1.1 (5.0 bila firmware FBox mendukung) |
| Broker | `mqtt.<domain>:8883` TLS 1.2; 1883 hanya di jaringan lokal saat commissioning |
| Client ID | `si-<station_code>` (lapangan), `si-backend-<n>` (server) |
| Auth | username = station\_code, password unik per station; ACL hanya boleh ke `si/v1/<station_code>/#` |
| Keep alive | 30 s |
| Clean session | false untuk lapangan (perintah QoS1 tertahan saat sinyal putus) |
| LWT | topik `si/v1/<code>/status`, payload `{"online":false}`, QoS1, retain |
| Birth message | payload `{"online":true,"fw":"...","ts":...}` ke topik yang sama, retain, saat connect |

### Pohon topik

Akar: `si/v1/<station_code>/` (contoh `si/v1/ST-IRG-001/tele`).

| Topik | Arah | QoS | Retain | Frekuensi | Isi |
| --- | --- | --- | --- | --- | --- |
| `status` | lapangan → cloud | 1 | ya | connect / LWT | online, versi firmware |
| `tele` | lapangan → cloud | 0 | tidak | tiap 10 s (Polling Interval) + saat perubahan besar | seluruh nilai proses |
| `state` | lapangan → cloud | 1 | ya | saat berubah | mode, gate\_status, motor, limit, interlock |
| `cmd` | cloud → lapangan | 1 | tidak | saat operator kirim | perintah kendali |
| `cmd/ack` | lapangan → cloud | 1 | tidak | per perintah | hasil perintah |
| `settings/set` | cloud → lapangan | 1 | tidak | saat Save | setpoint baru |
| `settings/state` | lapangan → cloud | 1 | ya | saat berubah + tiap 10 menit | readback setpoint dari PLC |
| `alarm` | lapangan → cloud | 1 | tidak | saat bit alarm berubah | kode + status |
| `time/sync` | cloud → lapangan | 1 | tidak | tiap 6 jam | epoch untuk RTC PLC |

### Payload (JSON, UTF-8, angka sudah dalam satuan teknik)

`tele`:

```json
{"ts":1797393076,"seq":10421,"wl":27.29,"wl_ofs":0.00,"gp":0.0,"hz":0.00,"amp":0.00,"vdc":0.0,"kw":0.00,"t_igbt":0.0,"t_rtcu":38.0,"batt":13.90,"rssi":71,"vfd_err":0,"vfd_warn":0,"hb":5512}
```

`state`:

```json
{"ts":1797393076,"mode":"AUTO","gate":"CLOSED","motor":"STOP","lim_open":false,"lim_close":true,"ilk_ok":true,"ilk_code":0,"plc_ok":true}
```

`cmd` (dari backend):

```json
{"cmd_id":"8f1c…","seq":317,"cmd":"SET_POSITION","value":45.0,"user":"operator01","ts":1797393100,"ttl":30}
```

Nilai `cmd`: `OPEN`, `CLOSE`, `STOP`, `SET_POSITION` (value 0–100), `SET_MODE` (value `AUTO`/`REMOTE`), `ACK_FAULT`. PLC mengabaikan perintah yang `ts + ttl` sudah lewat.

`cmd/ack`:

```json
{"cmd_id":"8f1c…","seq":317,"status":"ACCEPTED","code":0,"ts":1797393101}
```

Status: `ACCEPTED`, `REJECTED`, `DONE`, `FAILED`. Kode alasan tolak/gagal ada di bagian Logika kontrol.

`settings/set` dan `settings/state`:

```json
{"rev":12,"sp_hi":300.00,"sp_lo":200.00,"wl_ofs":0.00,"gp_max":100.0,"gp_min":0.0,"hz_open":30.0,"hz_close":25.0,"to_open":60,"to_close":60}
```

`alarm`:

```json
{"ts":1797393076,"code":"WL_HIGH","active":true,"value":27.42,"sp":20.00}
```

### Pemetaan FBox ke register PLC

FBox memetakan field JSON ke register PLC (bagian Register Map). Bila firmware FBox tidak bisa menyusun JSON bertingkat atau string `cmd_id`, gunakan **mode register-mirror**: FBox publish/subscribe nilai register apa adanya, dan backend yang menerjemahkan nama field. Kunci handshake tetap register `CMD_SEQ` / `ACK_SEQ` (bukan string `cmd_id`), sehingga kedua mode kompatibel. Alternatif cadangan: edge gateway Linux (Node-RED) membaca PLC via Modbus TCP lalu publish format JSON di atas.

### Keandalan

- Backend menandai station OFFLINE bila `status.online=false` atau tidak ada `tele` > 3 × polling interval (30 s).
- Perintah tanpa `cmd/ack` dalam 10 s → status TIMEOUT; backend tidak mengirim ulang otomatis.
- Duplikat dibuang memakai `seq`; telemetry dengan `ts` lebih lama dari snapshot tidak menimpa `devices` (tetap masuk `telemetry`).
- Opsional store-and-forward: PLC/FBox menyimpan `tele` saat 4G putus lalu mengirim ulang ke `tele/backfill`.

## Register map

Ada dua peta: (A) blok register di PLC Flexem FL7 yang dibaca/ditulis FBox dan menjadi kontrak web–PLC, dan (B) register Modbus RTU Delta ME300 yang dibaca/ditulis PLC lewat RS485. Peta A adalah usulan PRD dan harus dikunci bersama programmer PLC. Alamat peta B mengikuti konvensi komunikasi Delta dan **wajib diverifikasi** terhadap manual ME300 (bab komunikasi, grup parameter 09) dan firmware terpasang, sesuai catatan yang juga tampil di prototype.

Konvensi peta A: alamat holding register Modbus 4xxxx (offset 0 = 40001), fungsi 03 baca, 06/16 tulis. REAL = float32 IEEE-754 dua register, urutan word ditetapkan saat commissioning (default ABCD). Nilai sudah dalam satuan teknik. Nama tag PLC disarankan sama dengan kolom "Tag" agar FBox mudah dipetakan.

### A1. Blok telemetry (PLC → cloud, read-only) 40001–40040

| Alamat | Tag | Tipe | Satuan / isi | Field MQTT |
| --- | --- | --- | --- | --- |
| 40001 | HB | UINT16 | counter +1 tiap detik | tele.hb |
| 40002 | STATUS\_WORD | WORD | bit di tabel A5 | state.\* |
| 40003 | MODE | UINT16 | 0 LOCAL, 1 AUTO, 2 REMOTE | state.mode |
| 40004 | GATE\_STATUS | UINT16 | 0 CLOSED, 1 OPEN, 2 OPENING, 3 CLOSING, 4 STOPPED (tengah), 5 FAULT | state.gate |
| 40005 | MOTOR\_CMD | UINT16 | 0 STOP, 1 OPEN, 2 CLOSE | state.motor |
| 40006 | ILK\_CODE | UINT16 | 0 = siap; kode di bagian Logika kontrol | state.ilk\_code |
| 40007 | VFD\_ERR | UINT16 | kode fault ME300 (2100H byte rendah) | tele.vfd\_err |
| 40008 | VFD\_WARN | UINT16 | kode warning ME300 (2100H byte tinggi) | tele.vfd\_warn |
| 40009 | VFD\_STAT | WORD | salinan mentah 2101H | (diagnostik) |
| 40010 | RSSI | UINT16 | % sinyal 4G (0–100) | tele.rssi |
| 40011–40012 | WL\_RAW | REAL | m, level dari radar | tele.wl |
| 40013–40014 | WL\_COR | REAL | m, WL\_RAW + offset | (dihitung ulang backend) |
| 40015–40016 | GATE\_POS | REAL | % bukaan 0–100 | tele.gp |
| 40017–40018 | VFD\_HZ | REAL | Hz, frekuensi keluaran aktual | tele.hz |
| 40019–40020 | VFD\_AMP | REAL | A, arus keluaran | tele.amp |
| 40021–40022 | VFD\_VDC | REAL | V, DC bus | tele.vdc |
| 40023–40024 | VFD\_KW | REAL | kW, daya keluaran | tele.kw |
| 40025–40026 | T\_IGBT | REAL | °C, suhu IGBT / panel ("Flexem Temp") | tele.t\_igbt |
| 40027–40028 | T\_RTCU | REAL | °C | tele.t\_rtcu |
| 40029–40030 | BATT | REAL | V | tele.batt |
| 40031–40032 | WL\_ADC | REAL | mA mentah 4–20 sensor (diagnostik) | (opsional) |
| 40033–40034 | PLC\_TIME | UINT32 | epoch detik UTC | tele.ts |
| 40035 | ALARM\_W1 | WORD | bit alarm, tabel A6 | alarm |
| 40036 | ALARM\_W2 | WORD | cadangan bit alarm | alarm |
| 40037–40040 | — | — | cadangan | — |

### A2. Blok perintah (cloud → PLC, write) 40101–40110 dan ACK 40111–40115

| Alamat | Tag | Tipe | Isi |
| --- | --- | --- | --- |
| 40101 | CMD\_SEQ | UINT16 | Naik 1 tiap perintah baru (1–65535, lalu kembali ke 1). PLC mengeksekusi hanya saat nilainya berubah. **Ditulis paling akhir.** |
| 40102 | CMD\_CODE | UINT16 | 1 OPEN, 2 CLOSE, 3 STOP, 4 SET\_POSITION, 5 SET\_MODE, 6 ACK\_FAULT |
| 40103–40104 | CMD\_VALUE | REAL | posisi target % (kode 4) atau mode 1 AUTO / 2 REMOTE (kode 5) |
| 40105–40106 | CMD\_TS | UINT32 | epoch saat perintah dibuat |
| 40107 | CMD\_TTL | UINT16 | s; tolak bila PLC\_TIME > CMD\_TS + CMD\_TTL |
| 40108–40110 | — | — | cadangan |
| 40111 | ACK\_SEQ | UINT16 | PLC salin CMD\_SEQ yang sedang diproses |
| 40112 | ACK\_STATUS | UINT16 | 1 ACCEPTED, 2 REJECTED, 3 DONE, 4 FAILED |
| 40113 | ACK\_CODE | UINT16 | kode alasan (bagian Logika kontrol) |
| 40114–40115 | — | — | cadangan |

Urutan tulis dari FBox: CMD\_CODE, CMD\_VALUE, CMD\_TS, CMD\_TTL, lalu CMD\_SEQ. Lebih aman lagi bila kelima nilai ditulis dalam satu frame fungsi 16 (40101–40107).

### A3. Blok setpoint 40201–40220 (tulis) dan readback 40251–40270 (baca)

Readback memakai offset yang sama + 50. PLC hanya menyalin nilai tulis ke nilai aktif saat SET\_APPLY berubah dan semua nilai lolos validasi rentang.

| Tulis | Readback | Tag | Tipe | Satuan | Rentang |
| --- | --- | --- | --- | --- | --- |
| 40201–40202 | 40251–40252 | SP\_HI | REAL | m | 0–1000, > SP\_LO |
| 40203–40204 | 40253–40254 | SP\_LO | REAL | m | 0–1000 |
| 40205–40206 | 40255–40256 | WL\_OFS | REAL | m | -100–100 |
| 40207–40208 | 40257–40258 | GP\_MAX | REAL | % | 0–100, > GP\_MIN |
| 40209–40210 | 40259–40260 | GP\_MIN | REAL | % | 0–100 |
| 40211–40212 | 40261–40262 | HZ\_OPEN | REAL | Hz | 0–60 |
| 40213–40214 | 40263–40264 | HZ\_CLOSE | REAL | Hz | 0–60 |
| 40215 | 40265 | TO\_OPEN | UINT16 | s | 0–300 |
| 40216 | 40266 | TO\_CLOSE | UINT16 | s | 0–300 |
| 40217 | 40267 | SET\_REV | UINT16 | revisi | dari backend |
| 40218 | 40268 | SET\_APPLY / SET\_RESULT | UINT16 | tulis: naik 1 untuk menerapkan; baca: 0 OK, kode error bila ditolak |  |
| 40219–40220 | 40269–40270 | — | — | cadangan |  |

### A4. Sinkron waktu 40301–40302

TIME\_SYNC UINT32 epoch UTC, ditulis backend tiap 6 jam; PLC menyetel RTC bila selisih > 5 s.

### A5. Bit STATUS\_WORD (40002)

| Bit | Arti saat 1 |
| --- | --- |
| 0 | PLC run normal (plc\_connected) |
| 1 | Komunikasi PLC–VFD Modbus OK |
| 2 | Sensor level OK (4–20 mA dalam rentang) |
| 3 | Interlock siap (ILK\_CODE = 0) |
| 4 | Motor arah buka |
| 5 | Motor arah tutup |
| 6 | Limit switch buka aktif |
| 7 | Limit switch tutup aktif |
| 8 | VFD running |
| 9 | VFD fault |
| 10 | Emergency stop ditekan |
| 11 | Selector panel di LOCAL |
| 12 | Overload / over-torque |
| 13 | Timeout buka/tutup terjadi |
| 14 | Pintu panel terbuka (opsional) |
| 15 | Mains/PLN hilang, jalan dari baterai (opsional) |

### A6. Bit ALARM\_W1 (40035)

| Bit | Kode alarm | Severity | Pesan di web |
| --- | --- | --- | --- |
| 0 | WL\_HIGH | WARNING | Water level above high setpoint |
| 1 | WL\_LOW | WARNING | Water level below low setpoint |
| 2 | WL\_SENSOR | CRITICAL | Level sensor fault |
| 3 | VFD\_FAULT | CRITICAL | Inverter fault (kode di VFD\_ERR) |
| 4 | VFD\_COMM | CRITICAL | PLC–VFD communication lost |
| 5 | OPEN\_TIMEOUT | CRITICAL | Gate opening timeout |
| 6 | CLOSE\_TIMEOUT | CRITICAL | Gate closing timeout |
| 7 | LIMIT\_CONFLICT | CRITICAL | Open dan close limit aktif bersamaan |
| 8 | ESTOP | CRITICAL | Emergency stop active |
| 9 | BATT\_LOW | WARNING | Battery below 11.5 V |
| 10 | TEMP\_HIGH | WARNING | IGBT/panel temperature > 70 °C |
| 11 | POS\_DEVIATION | WARNING | Posisi aktual menyimpang > 5 % dari target |
| 12–15 | — | — | cadangan |

Alarm "Communication lost" (station tidak mengirim data) dibangkitkan backend, bukan PLC.

### B. Register Modbus RTU Delta ME300 (PLC master → VFD slave)

| Alamat | R/W | Parameter | Skala / isi | Dipetakan ke |
| --- | --- | --- | --- | --- |
| 2000H | W | Control command | bit 0–1: 01 stop, 10 run; bit 4–5: 01 forward (buka), 10 reverse (tutup) | dari MOTOR\_CMD |
| 2001H | W | Frequency command | 0.01 Hz (3000 = 30.00 Hz) | HZ\_OPEN / HZ\_CLOSE |
| 2002H | W | External fault / reset | bit 0 EF, bit 1 reset fault | ACK\_FAULT |
| 2100H | R | Error / warning code | byte rendah fault, byte tinggi warning | VFD\_ERR, VFD\_WARN |
| 2101H | R | Drive operation status | bit 0–1 status run/stop, bit 3–4 arah, bit 8–10 sumber perintah | VFD\_STAT, STATUS\_WORD.8 |
| 2102H | R | Frequency command (F) | 0.01 Hz | diagnostik |
| 2103H | R | Output frequency (H) | 0.01 Hz | (cadangan) |
| 2104H | R | Output current | 0.01 A | (cadangan) |
| 2200H | R | Output current | 0.01 A | VFD\_AMP |
| 2202H | R | Actual output frequency | 0.01 Hz | VFD\_HZ |
| 2203H | R | DC bus voltage | 0.1 V | VFD\_VDC |
| 2204H | R | Output voltage | 0.1 V | (opsional) |
| 2206H | R | Output power | 0.001 kW | VFD\_KW |
| 220EH | R | IGBT temperature | 0.1 °C | T\_IGBT |

Pembacaan dilakukan dalam dua blok fungsi 03 (2100H–2104H dan 2200H–220EH) agar siklus RS485 pendek. Skala setiap register harus dicek di manual karena berbeda antar seri Delta.

**Parameter ME300 yang harus diset (verifikasi nomor di manual):** sumber frekuensi = RS485 (00-20), sumber perintah run = RS485 (00-21), alamat komunikasi = 1 (09-00), baud 19.2 kbps (09-01), protokol RTU 8N1 atau 8N2 (09-04), perlakuan saat komunikasi putus = stop dengan ramp (09-02), timeout komunikasi 3 s (09-03), waktu akselerasi/deselerasi sesuai beban pintu.

**Link fisik:** RS485 2 kawat, terminasi 120 Ω di kedua ujung, kabel twisted pair berpelindung, ground pelindung satu sisi.

## Logika kontrol, interlock, dan alarm

PLC adalah penentu akhir: web hanya meminta, PLC memutuskan boleh atau tidak. Keselamatan tidak boleh bergantung pada koneksi 4G.

### Alur perintah dari web sampai PLC

1. Operator klik OPEN; frontend memanggil `POST /stations/:id/command`.
2. Backend cek role, mode REMOTE, station online, interlock READY menurut snapshot terakhir; bila gagal langsung 409 dengan alasan.
3. Backend membuat baris `commands` (status SENT), menaikkan `seq`, publish `si/v1/<code>/cmd` QoS1.
4. FBox menulis blok 40101–40107 ke PLC.
5. PLC mendeteksi CMD\_SEQ berubah, cek TTL dan interlock, mengisi ACK\_SEQ + ACK\_STATUS = ACCEPTED atau REJECTED + ACK\_CODE.
6. FBox publish `cmd/ack`; backend memperbarui `commands` dan mendorong `command.update` lewat WebSocket.
7. Setelah gerakan selesai (limit tercapai, target posisi tercapai ± 1 %, atau STOP), PLC set ACK\_STATUS = DONE; bila timeout/fault, FAILED.

### Perilaku per mode

| Mode | Siapa menggerakkan pintu | Perintah web |
| --- | --- | --- |
| AUTO | Logika setpoint PLC | Ditolak (kode 10), kecuali SET\_MODE dan STOP |
| REMOTE | Perintah web | OPEN, CLOSE, STOP, SET\_POSITION diterima bila interlock siap |
| LOCAL | Tombol panel lapangan | Semua ditolak (kode 11); mode hanya bisa keluar dari LOCAL lewat selector fisik |

### Logika AUTO (dijalankan PLC)

- WL\_COR > SP\_HI → buka pintu bertahap (step 10 % per siklus 60 s) sampai GP\_MAX, kecepatan HZ\_OPEN.
- WL\_COR < SP\_LO → tutup bertahap sampai GP\_MIN, kecepatan HZ\_CLOSE.
- Di antara SP\_LO dan SP\_HI → pertahankan posisi (deadband). Histeresis 2 % dari rentang setpoint untuk mencegah pintu bolak-balik.
- Gerakan berhenti bila TO\_OPEN / TO\_CLOSE terlampaui → alarm OPEN\_TIMEOUT / CLOSE\_TIMEOUT dan mode tetap AUTO tetapi terkunci sampai ACK\_FAULT.
- Ukuran step dan siklus adalah usulan; nilai final ditetapkan saat commissioning.

### Kode interlock / penolakan (ILK\_CODE dan ACK\_CODE)

| Kode | Arti |
| --- | --- |
| 0 | OK |
| 1 | Emergency stop aktif |
| 2 | VFD fault |
| 3 | Komunikasi PLC–VFD putus |
| 4 | Limit switch konflik |
| 5 | Sudah di limit arah yang diminta |
| 6 | Posisi target di luar GP\_MIN–GP\_MAX |
| 7 | Timeout terakhir belum di-reset |
| 8 | Tegangan baterai terlalu rendah untuk gerak |
| 10 | Mode AUTO |
| 11 | Mode LOCAL |
| 12 | Perintah kedaluwarsa (TTL) |
| 13 | Kode perintah tidak dikenal |
| 14 | Perintah lain sedang berjalan (kecuali STOP) |

### Aturan keselamatan wajib di PLC

- STOP selalu diterima di mode apa pun dan mendahului perintah lain.
- Limit switch buka/tutup memutus perintah motor secara hardwired, bukan hanya di program.
- Bila heartbeat broker/FBox hilang > 60 s saat mode REMOTE dan motor bergerak, PLC menghentikan motor (fail-safe). Mode tidak berubah otomatis.
- Pembalikan arah memerlukan jeda minimal 2 s setelah motor berhenti.

### Alarm engine (backend)

- Sumber alarm: bit ALARM\_W1 dari PLC, ditambah alarm backend: Communication lost (tidak ada data > 30 s, CRITICAL) dan Stale data (> 120 s).
- Alarm aktif saat bit naik; event "Alarm cleared" saat bit turun. Acknowledge tidak menghapus alarm yang kondisinya masih ada.
- Satu alarm per kode per station aktif dalam satu waktu (tanpa duplikat saat bit berkedip, debounce 10 s).
- Email dikirim saat alarm baru CRITICAL/WARNING, maksimal 1 email per kode per station per 15 menit.

## Kebutuhan non-fungsional, keamanan, dan desain

### Kinerja dan ketersediaan

| Kebutuhan | Target |
| --- | --- |
| Latensi telemetry PLC → layar | ≤ 12 s (polling 10 s + transport) |
| Latensi perintah klik → ACK | ≤ 5 s pada 4G normal |
| Waktu muat halaman pertama | ≤ 2 s di 4G, bundle JS ≤ 500 KB gzip |
| Grafik 30 hari | ≤ 1,5 s (data agregat) |
| Uptime backend + broker | 99,5 % per bulan |
| Skala | 50 station tanpa perubahan arsitektur; 1 pesan tele/10 s/station |
| Retensi | mentah 90 hari, agregat 2 tahun, audit 5 tahun |

### Keamanan

- HTTPS wajib, HSTS; MQTT hanya TLS dari internet.
- Kredensial MQTT unik per station + ACL per topik; backend satu-satunya yang boleh publish ke `cmd` dan `settings/set`.
- Password di-hash (bcrypt/argon2), lockout setelah 5 gagal, OTP untuk Admin.
- Rate limit perintah: maksimal 1 perintah per station per 2 s per user.
- Semua perintah dan perubahan setpoint/konfigurasi masuk audit log.
- PLC memvalidasi ulang rentang nilai; validasi web hanya kenyamanan.
- Port Modbus TCP PLC tidak dibuka ke internet.

### Arahan desain UI v2

- Pertahankan informasi dan alur prototype; desain baru bebas pada tata letak, warna, dan komponen.
- Tema gelap (default) dan terang; warna status konsisten: hijau ONLINE/normal, kuning WARNING, merah CRITICAL/FAULT, abu OFFLINE/basi.
- Angka proses memakai font monospace (prototype: JetBrains Mono) dengan satuan selalu tampil; teks UI Inter atau sejenis.
- Setiap nilai menampilkan umur data; nilai > 30 s diberi warna redup dan ikon jam.
- Tombol kendali besar, jelas terkunci beserta alasannya (mis. "Mode AUTO"); konfirmasi untuk aksi yang menggerakkan pintu.
- Responsif: Dashboard, Station, dan Remote Control dapat dipakai di ponsel 360 px.
- Aksesibilitas: kontras WCAG AA, status tidak hanya dibedakan dengan warna.
- Bahasa UI Indonesia dengan istilah teknis Inggris seperti prototype; format waktu `DD-MM-YYYY HH.mm.ss` WIB.

### Teknologi yang disarankan

| Lapisan | Pilihan |
| --- | --- |
| Frontend | React + Vite (prototype sudah Vite), Tailwind, Recharts atau ECharts, TanStack Query, Socket.IO client |
| Backend | Node.js (NestJS/Express) atau Python FastAPI; klien MQTT `mqtt.js` / `paho` |
| Broker | EMQX (dashboard, ACL, rule engine) atau Mosquitto |
| Database | PostgreSQL 16 + TimescaleDB |
| Deploy | Docker Compose di VPS, reverse proxy Nginx/Caddy, backup harian |

## Pengujian, commissioning, dan roadmap

### Rencana uji

| Tahap | Cara | Kriteria lulus |
| --- | --- | --- |
| Unit / API | Test otomatis tiap endpoint dan role | Semua FR punya test; role salah → 403 |
| Simulator PLC | Skrip yang meniru FBox: publish `tele`/`state`/`alarm`, menjawab `cmd` sesuai tabel kode | Web berfungsi penuh tanpa hardware |
| Bench test | PLC FL7 + ME300 + motor kecil di meja, FBox ke broker staging | Semua register A1–A3 terbaca benar; 7 langkah alur perintah lolos |
| FAT | Panel lengkap di workshop | Uji semua interlock (kode 1–14), fail-safe putus 4G, STOP saat bergerak |
| SAT | Di lokasi, per station | Kalibrasi level (offset), posisi 0/100 %, limit switch, timeout, alarm email terkirim |
| Soak test | 7 hari berjalan | Availability ≥ 99 %, tanpa perintah hilang |

### Checklist commissioning per station

- [ ] Set parameter ME300 (komunikasi RS485, sumber frekuensi dan perintah) dan cek register 2100H–220EH terbaca.
- [ ] Tetapkan urutan word REAL di PLC dan FBox; cocokkan dengan backend.
- [ ] Kalibrasi radar: 4 mA dan 20 mA ke meter, isi WL\_OFS.
- [ ] Kalibrasi posisi pintu 0 % dan 100 %.
- [ ] Uji limit switch buka/tutup dan emergency stop.
- [ ] Daftarkan kredensial MQTT station dan uji LWT (cabut antena).
- [ ] Masukkan setpoint final dan verifikasi readback di web.
- [ ] Uji alarm email ke alamat operasional.

### Roadmap

| Fase | Isi | Estimasi |
| --- | --- | --- |
| 1. Fondasi | Skema DB, auth + role, broker + ACL, simulator PLC | 2 minggu |
| 2. Monitoring | Dashboard, Station, Inverter, Trend, WebSocket | 3 minggu |
| 3. Kendali | Remote Control, Auto Setting, alur ACK, audit log | 2 minggu |
| 4. Alarm & laporan | Alarm engine, email, Reports, Export | 2 minggu |
| 5. Integrasi lapangan | Bench test, FAT, SAT 3 station | 3 minggu |
| 6. Desain akhir & hardening | Polishing UI, uji keamanan, soak test | 2 minggu |

### Pertanyaan terbuka

- Satuan water level: prototype menampilkan 27,29 m dengan setpoint 200–300 m dan skala skematik 0–350; sangat mungkin satuannya cm. Perlu dipastikan sebelum register WL dikunci.
- Setpoint di alarm event prototype (2,00 m dan 20,00 m) berbeda dengan form Auto Setting (200/300); konfirmasi sumber setpoint yang benar.
- "Flexem Temp" berasal dari sensor PLC/panel atau IGBT inverter (220EH)?
- Apakah firmware FBox yang terpasang mendukung MQTT ke broker pihak ketiga dengan JSON kustom, atau perlu mode register-mirror / edge gateway?
- Sumber posisi pintu: encoder, potensiometer, atau estimasi waktu jalan motor?
- Apakah RTCU perangkat terpisah dari FBox, dan bagaimana datanya masuk ke PLC?
- Apakah mode REMOTE boleh dipilih dari web, atau hanya dari selector fisik?
