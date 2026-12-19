#!/usr/bin/env python3
"""Simulator perangkat AWLR / pintu air lewat MQTT (pengganti cmd/simulator/main.go).

Perilaku mengikuti simulator Go. Satu koneksi MQTT per stasiun (masing-masing
dengan Last Will sendiri), sehingga tiap stasiun bisa memakai user broker sendiri
sesuai ACL (mis. sim-kdr01 hanya boleh awlr/v1/AWLR-KDR-01/#).

Contoh (dari PC, lewat jalur publik TLS):
    export SIM_MQTT_PASSWORD_SIM_KDR01='...'   # password user sim-kdr01
    export SIM_MQTT_PASSWORD_SIM_KDR03='...'   # password user sim-kdr03
    python sim_awlr.py --host 43.134.53.192 --port 8885 --tls \\
        --stations "AWLR-KDR-01:awlr:5:sim-kdr01,AWLR-KDR-03:gate:3.8:sim-kdr03" \\
        --interval 5 --backfill 2h

Format --stations: KODE:jenis:tinggi_sensor[:user]  (jenis = awlr | gate).
Password dicari berurutan: env SIM_MQTT_PASSWORD_<USER> (huruf besar, '-' jadi '_'),
env SIM_MQTT_PASSWORD, lalu --password (tidak disarankan: terlihat di daftar proses).

Kode tolak (cmd/ack "code") sama dengan simulator Go:
  5 sudah di batas, 6 nilai di luar gp_min..gp_max, 10 mode AUTO, 11 mode LOCAL,
  12 perintah kedaluwarsa (ts+ttl), 13 perintah tidak dikenal.
"""
from __future__ import annotations

import argparse
import json
import math
import os
import random
import re
import signal
import ssl
import sys
import threading
import time

try:
    import paho.mqtt.client as mqtt
    from paho.mqtt.enums import CallbackAPIVersion
except ImportError:  # pragma: no cover
    sys.exit("paho-mqtt >= 2 belum terpasang: pip install 'paho-mqtt>=2,<3'")

ALARM_CODES = {"WL_SENSOR", "VFD_FAULT", "VFD_COMM", "OPEN_TIMEOUT", "CLOSE_TIMEOUT",
               "LIMIT_CONFLICT", "ESTOP", "BATT_LOW", "TEMP_HIGH", "POS_DEVIATION"}


def log(msg: str) -> None:
    print(time.strftime("%H:%M:%S"), msg, flush=True)


def parse_duration(s: str) -> float:
    """'0h', '90m', '48h', '2d', '30s', '1h30m' -> detik."""
    s = s.strip().lower()
    if s in ("", "0"):
        return 0.0
    parts = re.findall(r"(\d+(?:\.\d+)?)([smhd])", s)
    if not parts or "".join(a + b for a, b in parts) != s:
        raise argparse.ArgumentTypeError(f"durasi tidak valid: {s!r} (contoh 0h, 30m, 48h, 2d)")
    mult = {"s": 1, "m": 60, "h": 3600, "d": 86400}
    return sum(float(n) * mult[u] for n, u in parts)


def password_for(user: str, cli_password: str | None) -> str | None:
    if user:
        key = "SIM_MQTT_PASSWORD_" + re.sub(r"[^A-Z0-9]", "_", user.upper())
        if os.environ.get(key):
            return os.environ[key]
    return os.environ.get("SIM_MQTT_PASSWORD") or cli_password


class Station:
    def __init__(self, code: str, gate: bool, height: float, index: int, prefix: str, user: str):
        self.code, self.gate, self.height, self.user = code, gate, height, user
        self.phase = index * 1.7
        self.base = height * 0.45
        self.prefix = prefix
        self.lock = threading.RLock()
        self.mode = "REMOTE"
        self.pos = 30.0
        self.target = 30.0
        self.moving = ""  # "", OPEN, CLOSE
        self.cmd_id = ""
        self.cmd_seq = 0
        self.sp_hi: float | None = None
        self.sp_lo: float | None = None
        self.gp_min = 0.0
        self.gp_max = 100.0
        self.estop = False
        self.last_elev = 0.0
        self.client: mqtt.Client | None = None
        self.connected = threading.Event()
        self.auth_failed = False

    # ---- MQTT ----
    def topic(self, sub: str) -> str:
        return f"{self.prefix}/{self.code}/{sub}"

    def connect(self, args, password: str | None) -> None:
        c = mqtt.Client(CallbackAPIVersion.VERSION2,
                        client_id=f"sim-{self.code}-{random.randrange(10**6)}",
                        protocol=mqtt.MQTTv311, clean_session=True)
        if self.user:
            c.username_pw_set(self.user, password)
        c.will_set(self.topic("status"), json.dumps({"online": False}), qos=1, retain=True)
        if args.tls:
            ctx = ssl.create_default_context(cafile=args.cafile)
            if args.insecure:
                ctx.check_hostname = False
                ctx.verify_mode = ssl.CERT_NONE
            c.tls_set_context(ctx)
        c.reconnect_delay_set(1, 30)
        c.on_connect = self._on_connect
        c.on_disconnect = self._on_disconnect
        c.message_callback_add(self.topic("cmd"), self._on_cmd_msg)
        c.message_callback_add(self.topic("settings/set"), self._on_settings_msg)
        self.client = c
        c.connect_async(args.host, args.port, keepalive=30)
        c.loop_start()

    def _on_connect(self, c, _ud, _flags, reason, _props):
        if reason.is_failure:
            log(f"{self.code}: koneksi ditolak broker: {reason}")
            if "authori" in str(reason).lower() or "password" in str(reason).lower():
                self.auth_failed = True
            return
        log(f"{self.code}: terhubung ke broker")
        self.pub("status", {"online": True, "fw": "sim-py-1.0"}, 1, True)
        if self.gate:
            c.subscribe([(self.topic("cmd"), 1), (self.topic("settings/set"), 1)])
            self.send_state()
        self.connected.set()

    def _on_disconnect(self, _c, _ud, _flags, reason, _props):
        self.connected.clear()
        if reason.is_failure:
            log(f"{self.code}: koneksi terputus ({reason}), menyambung ulang...")

    def pub(self, sub: str, payload: dict, qos: int = 0, retain: bool = False):
        assert self.client is not None
        return self.client.publish(self.topic(sub), json.dumps(payload, separators=(",", ":")), qos=qos, retain=retain)

    # ---- data ----
    def elevation(self, t: float) -> float:
        h = t / 3600
        e = (self.base + 0.6 * math.sin(2 * math.pi * h / 24 + self.phase)
             + 0.25 * math.sin(2 * math.pi * h / 7.3 + self.phase * 2) + random.random() * 0.03)
        if self.gate:
            e -= self.pos / 100 * 0.3  # pintu terbuka menurunkan muka air hulu
        return max(0.05, e)

    def send_tele(self, t: float):
        with self.lock:
            elev = self.elevation(t)
            self.last_elev = elev
            p = {"ts": int(t), "dist": round(self.height - elev, 3),
                 "batt": round(12.4 + random.random() * 0.9, 2), "rssi": 55 + random.randrange(35)}
            if self.gate:
                p["gp"] = round(self.pos, 1)
        return self.pub("tele", p, 0, False)

    def backfill(self, seconds: float) -> None:
        now = time.time()
        t, n = now - seconds, 0
        while t < now - 60:
            self.send_tele(t)
            n += 1
            if n % 50 == 0:
                time.sleep(0.05)
            t += 300
        log(f"{self.code}: {n} data riwayat dikirim")

    def send_alarm(self, code: str, active: bool, value: float | None):
        p: dict = {"code": code, "active": active}
        if value is not None:
            p["value"] = value
        log(f"{self.code}: alarm {code} {'AKTIF' if active else 'normal'}")
        return self.pub("alarm", p, 1, False)

    # ---- pintu air ----
    def gate_status(self) -> str:
        if self.moving == "OPEN":
            return "OPENING"
        if self.moving == "CLOSE":
            return "CLOSING"
        if self.pos <= 0.5:
            return "CLOSED"
        if self.pos >= 99.5:
            return "OPEN"
        return "STOPPED"

    def send_state(self):
        with self.lock:
            st = {"mode": self.mode, "gate": self.gate_status(), "motor": self.moving or "STOP",
                  "gp": round(self.pos, 1), "lim_open": self.pos >= 99.5, "lim_close": self.pos <= 0.5,
                  "ilk_ok": not self.estop, "ilk_code": 1 if self.estop else 0}
        return self.pub("state", st, 1, True)

    def ack(self, cmd_id: str, seq: int, status: str, code: int = 0):
        log(f"{self.code}: ack {status}" + (f" (kode {code})" if code else ""))
        return self.pub("cmd/ack", {"cmd_id": cmd_id, "seq": seq, "status": status, "code": code,
                                    "ts": int(time.time())}, 1, False)

    # Callback paho berjalan di thread jaringan: kerjakan di thread lain agar tidak memblokir.
    def _on_cmd_msg(self, _c, _ud, msg):
        threading.Thread(target=self.on_cmd, args=(msg.payload,), daemon=True).start()

    def _on_settings_msg(self, _c, _ud, msg):
        threading.Thread(target=self.on_settings, args=(msg.payload,), daemon=True).start()

    def on_cmd(self, raw: bytes) -> None:
        try:
            c = json.loads(raw)
            cmd_id, seq, cmd = str(c.get("cmd_id", "")), int(c.get("seq") or 0), str(c.get("cmd", "")).upper()
            value, ts, ttl = c.get("value"), int(c.get("ts") or 0), int(c.get("ttl") or 0)
        except (ValueError, TypeError, AttributeError):
            return
        log(f"{self.code}: perintah {cmd} {'' if value is None else value}")
        time.sleep(0.4)  # waktu proses PLC
        if ts + ttl < time.time():
            self.ack(cmd_id, seq, "REJECTED", 12)
            return
        self.lock.acquire()
        try:
            if cmd in ("STOP", "SET_MODE"):
                if cmd == "SET_MODE":
                    self.mode = str(value or "").upper()
                self.moving, self.cmd_id = "", ""
                reject_code, finish = None, "now"
            else:
                reject_code, finish = self._plan_move(cmd, value), None
                if reject_code is None:
                    if self.target > self.pos:
                        self.moving = "OPEN"
                    elif self.target < self.pos:
                        self.moving = "CLOSE"
                    self.cmd_id, self.cmd_seq = cmd_id, seq
                    finish = "now" if self.moving == "" else "motor"
        finally:
            self.lock.release()
        if reject_code is not None:
            self.ack(cmd_id, seq, "REJECTED", reject_code)
            return
        self.ack(cmd_id, seq, "ACCEPTED", 0)
        if cmd in ("STOP", "SET_MODE"):
            self.send_state()
            self.ack(cmd_id, seq, "DONE", 0)
            return
        if finish == "now":
            self.ack(cmd_id, seq, "DONE", 0)
        self.send_state()

    def _plan_move(self, cmd: str, value) -> int | None:
        """Dipanggil dengan lock. Mengisi target; kembalikan kode tolak atau None."""
        if self.mode == "AUTO":
            return 10
        if self.mode == "LOCAL":
            return 11
        if cmd == "OPEN":
            if self.pos >= self.gp_max - 0.5:
                return 5
            self.target = self.gp_max
        elif cmd == "CLOSE":
            if self.pos <= self.gp_min + 0.5:
                return 5
            self.target = self.gp_min
        elif cmd == "SET_POSITION":
            try:
                v = float(value)
            except (TypeError, ValueError):
                return 6
            if v < self.gp_min or v > self.gp_max:
                return 6
            self.target = v
        else:
            return 13
        return None

    def step_motor(self, step: float = 2.0) -> None:
        """Gerakkan pintu `step` % per detik menuju target."""
        with self.lock:
            if self.moving == "":
                return
            if self.moving == "OPEN":
                self.pos = min(self.target, self.pos + step)
            else:
                self.pos = max(self.target, self.pos - step)
            finished = abs(self.pos - self.target) < 0.01
            cid, seq = self.cmd_id, self.cmd_seq
            if finished:
                self.moving, self.cmd_id = "", ""
        self.send_state()
        if finished and cid:
            self.ack(cid, seq, "DONE", 0)

    def on_settings(self, raw: bytes) -> None:
        try:
            p = json.loads(raw)
            sp_hi = None if p.get("sp_hi") is None else float(p["sp_hi"])
            sp_lo = None if p.get("sp_lo") is None else float(p["sp_lo"])
            gp_min, gp_max = float(p.get("gp_min") or 0), float(p.get("gp_max") or 0)
        except (ValueError, TypeError, AttributeError):
            return
        with self.lock:
            self.sp_hi, self.sp_lo, self.gp_min, self.gp_max = sp_hi, sp_lo, gp_min, gp_max
        log(f"{self.code}: aturan diterima sp_hi={sp_hi} sp_lo={sp_lo} gp={gp_min}..{gp_max}")
        time.sleep(0.3)
        self.pub("settings/state", {"sp_hi": sp_hi, "sp_lo": sp_lo, "gp_min": gp_min, "gp_max": gp_max}, 1, True)

    def auto_logic(self) -> None:
        """Logika AUTO PLC: buka/tutup 10% bila elevasi di luar sp_lo..sp_hi."""
        with self.lock:
            if self.mode != "AUTO" or self.sp_hi is None or self.sp_lo is None or self.moving:
                return
            if self.last_elev > self.sp_hi and self.pos < self.gp_max:
                self.target, self.moving = min(self.gp_max, self.pos + 10), "OPEN"
            elif self.last_elev < self.sp_lo and self.pos > self.gp_min:
                self.target, self.moving = max(self.gp_min, self.pos - 10), "CLOSE"

    def shutdown(self) -> None:
        if self.client is None:
            return
        if self.connected.is_set():
            info = self.pub("status", {"online": False}, 1, True)
            try:
                info.wait_for_publish(timeout=3)
            except (RuntimeError, ValueError):
                pass
        self.client.disconnect()
        self.client.loop_stop()


def parse_stations(text: str, prefix: str, default_user: str) -> list[Station]:
    out = []
    for i, item in enumerate(x.strip() for x in text.split(",") if x.strip()):
        parts = item.split(":")
        if len(parts) not in (3, 4) or parts[1] not in ("awlr", "gate"):
            sys.exit(f"format stasiun salah: {item!r} (KODE:awlr|gate:tinggi[:user])")
        try:
            h = float(parts[2])
        except ValueError:
            sys.exit(f"tinggi sensor salah: {item!r}")
        user = parts[3] if len(parts) == 4 else default_user
        out.append(Station(parts[0], parts[1] == "gate", h, i, prefix, user))
    return out


def parse_alarms(items: list[str]):
    out = []
    for it in items:
        p = it.split(":")
        if len(p) < 2 or p[1].upper() not in ALARM_CODES:
            sys.exit(f"--alarm salah: {it!r}. Format KODE_STASIUN:ALARM[:on|off][:nilai], "
                     f"ALARM salah satu dari {', '.join(sorted(ALARM_CODES))}")
        active = True if len(p) < 3 or p[2] == "" else p[2].lower() in ("on", "1", "true", "aktif")
        value = float(p[3]) if len(p) > 3 and p[3] else None
        out.append((p[0], p[1].upper(), active, value))
    return out


def main() -> int:
    ap = argparse.ArgumentParser(description="Simulator perangkat AWLR lewat MQTT",
                                 formatter_class=argparse.RawDescriptionHelpFormatter, epilog=__doc__)
    ap.add_argument("--host", default="127.0.0.1")
    ap.add_argument("--port", type=int, help="bawaan 8885 dengan --tls, 1884 tanpa TLS")
    ap.add_argument("--tls", action="store_true", help="pakai TLS (verifikasi sertifikat dengan CA sistem)")
    ap.add_argument("--cafile", help="berkas CA khusus (opsional)")
    ap.add_argument("--insecure", action="store_true", help="lewati verifikasi sertifikat (hanya uji)")
    ap.add_argument("--user", default="", help="user broker bawaan untuk stasiun tanpa :user")
    ap.add_argument("--password", help="tidak disarankan; pakai env SIM_MQTT_PASSWORD[_<USER>]")
    ap.add_argument("--prefix", default="awlr/v1")
    ap.add_argument("--stations", default="AWLR-KDR-01:awlr:5,AWLR-KDR-03:gate:3.8")
    ap.add_argument("--interval", type=float, default=5.0, help="detik antar kirim tele")
    ap.add_argument("--backfill", type=parse_duration, default=0.0, help="kirim riwayat mundur, mis. 48h")
    ap.add_argument("--once", action="store_true", help="kirim satu pesan per stasiun lalu keluar")
    ap.add_argument("--alarm", action="append", default=[],
                    help="KODE:ALARM[:on|off][:nilai], mis. AWLR-KDR-01:BATT_LOW (boleh berulang)")
    ap.add_argument("--step", type=float, default=2.0, help="kecepatan pintu, %% per detik")
    args = ap.parse_args()
    if args.port is None:
        args.port = 8885 if args.tls else 1884
    if args.interval <= 0:
        ap.error("--interval harus > 0")

    prefix = args.prefix.strip("/")
    stations = parse_stations(args.stations, prefix, args.user)
    by_code = {s.code: s for s in stations}
    alarms = parse_alarms(args.alarm)
    for code, *_ in alarms:
        if code not in by_code:
            sys.exit(f"--alarm untuk {code} tetapi stasiun itu tidak ada di --stations")
    if args.password:
        log("peringatan: --password terlihat di daftar proses; lebih aman lewat env SIM_MQTT_PASSWORD")

    for s in stations:
        pw = password_for(s.user, args.password)
        if s.user and not pw:
            sys.exit(f"password untuk user {s.user!r} belum diisi (env SIM_MQTT_PASSWORD_"
                     f"{re.sub(r'[^A-Z0-9]', '_', s.user.upper())} atau SIM_MQTT_PASSWORD)")
        s.connect(args, pw)

    deadline = time.time() + 20
    for s in stations:
        while not s.connected.wait(0.5):
            if s.auth_failed or time.time() > deadline:
                for x in stations:
                    x.shutdown()
                sys.exit(f"{s.code}: gagal terhubung ke {args.host}:{args.port}")

    if args.backfill > 0:
        for s in stations:
            s.backfill(args.backfill)

    pending = []
    for code, alarm, active, value in alarms:
        pending.append(by_code[code].send_alarm(alarm, active, value))

    if args.once:
        for s in stations:
            pending.append(s.send_tele(time.time()))
            log(f"{s.code}: 1 data tele dikirim")
        for info in pending:
            try:
                info.wait_for_publish(timeout=5)
            except (RuntimeError, ValueError):
                pass
        time.sleep(0.5)
        for s in stations:
            s.shutdown()
        return 0

    stop = threading.Event()
    signal.signal(signal.SIGINT, lambda *_: stop.set())
    signal.signal(signal.SIGTERM, lambda *_: stop.set())
    log(f"simulator berjalan untuk {len(stations)} stasiun, interval {args.interval:g} s. Ctrl+C untuk berhenti.")
    for s in stations:
        s.send_tele(time.time())

    next_tele = time.monotonic() + args.interval
    while not stop.wait(1.0):
        for s in stations:
            if s.gate and s.connected.is_set():
                s.step_motor(args.step)
        if time.monotonic() >= next_tele:
            next_tele += args.interval
            for s in stations:
                if s.connected.is_set():
                    s.send_tele(time.time())
                    if s.gate:
                        s.auto_logic()
    log("berhenti, mengirim status offline...")
    for s in stations:
        s.shutdown()
    return 0


if __name__ == "__main__":
    sys.exit(main())
