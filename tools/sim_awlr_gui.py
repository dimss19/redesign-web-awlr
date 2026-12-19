#!/usr/bin/env python3
"""GUI simulator AWLR (tkinter). Logika stasiun dipakai dari sim_awlr.py.

Jalankan:  python sim_awlr_gui.py      (butuh paho-mqtt>=2, lihat requirements.txt)
Password hanya disimpan di memori, tidak ditulis ke file.
"""
import queue
import threading
import time
import tkinter as tk
from tkinter import ttk, scrolledtext, messagebox
from types import SimpleNamespace

import sim_awlr as sim

ROWS = [  # kode, jenis, tinggi, user
    ("AWLR-KDR-01", "awlr", "5", "sim-kdr01"),
    ("AWLR-KDR-03", "gate", "3.8", "sim-kdr03"),
    ("", "awlr", "5", ""),
    ("", "awlr", "5", ""),
]


class Runner:
    """Jalankan stasiun di thread latar (tanpa GUI, bisa diuji sendiri)."""

    def __init__(self, log):
        sim.log = log  # semua pesan sim_awlr masuk ke GUI
        self.log = log
        self.stations = []
        self.stop_ev = threading.Event()
        self.thread = None

    def start(self, conn, rows, interval, backfill):
        self.stop_ev.clear()
        self.thread = threading.Thread(target=self._run, args=(conn, rows, interval, backfill), daemon=True)
        self.thread.start()

    def stop(self):
        self.stop_ev.set()

    def running(self):
        return self.thread is not None and self.thread.is_alive()

    def _run(self, conn, rows, interval, backfill):
        self.stations = [sim.Station(code, kind == "gate", h, i, conn.prefix, user)
                         for i, (code, kind, h, user, _) in enumerate(rows)]
        try:
            for st, row in zip(self.stations, rows):
                st.connect(conn, row[4])
            deadline = time.time() + 20
            for st in self.stations:
                while not st.connected.wait(0.5):
                    if st.auth_failed or time.time() > deadline or self.stop_ev.is_set():
                        self.log(f"{st.code}: gagal terhubung ke {conn.host}:{conn.port}")
                        return
            if backfill > 0:
                for st in self.stations:
                    st.backfill(backfill)
            for st in self.stations:
                st.send_tele(time.time())
            self.log(f"berjalan: {len(self.stations)} stasiun, interval {interval:g} s")
            next_tele = time.monotonic() + interval
            while not self.stop_ev.wait(1.0):
                for st in self.stations:
                    if st.gate and st.connected.is_set():
                        st.step_motor()
                if time.monotonic() >= next_tele:
                    next_tele += interval
                    for st in self.stations:
                        if st.connected.is_set():
                            st.send_tele(time.time())
                            if st.gate:
                                st.auto_logic()
        except Exception as e:  # tampilkan, jangan diam
            self.log(f"error: {e}")
        finally:
            for st in self.stations:
                st.shutdown()
            self.log("berhenti")

    def alarm(self, code, alarm, active):
        st = next((s for s in self.stations if s.code == code and s.connected.is_set()), None)
        if st is None:
            self.log(f"{code}: belum terhubung")
            return
        st.send_alarm(alarm, active, None)


class App:
    def __init__(self, root):
        self.root = root
        self.q = queue.Queue()
        self.runner = Runner(lambda m: self.q.put(time.strftime("%H:%M:%S ") + m))
        root.title("Simulator AWLR")

        f = ttk.LabelFrame(root, text="Broker MQTT")
        f.pack(fill="x", padx=8, pady=4)
        self.host = self._entry(f, "Host", "pindai.web.id", 0, 0, 22)
        self.port = self._entry(f, "Port", "8885", 0, 2, 6)
        self.prefix = self._entry(f, "Prefix", "awlr/v1", 0, 4, 10)
        self.tls = tk.BooleanVar(value=True)
        self.insecure = tk.BooleanVar(value=False)
        ttk.Checkbutton(f, text="TLS", variable=self.tls).grid(row=1, column=1, sticky="w")
        ttk.Checkbutton(f, text="Lewati cek sertifikat", variable=self.insecure).grid(row=1, column=3, columnspan=3, sticky="w")

        f = ttk.LabelFrame(root, text="Stasiun (kode harus sama dengan di web)")
        f.pack(fill="x", padx=8, pady=4)
        for c, t in enumerate(["Aktif", "Kode", "Jenis", "Tinggi sensor (m)", "User MQTT", "Password"]):
            ttk.Label(f, text=t).grid(row=0, column=c, padx=2)
        self.rows = []
        for r, (code, kind, h, user) in enumerate(ROWS, start=1):
            on = tk.BooleanVar(value=bool(code))
            w = [tk.StringVar(value=v) for v in (code, kind, h, user, "")]
            ttk.Checkbutton(f, variable=on).grid(row=r, column=0)
            ttk.Entry(f, textvariable=w[0], width=16).grid(row=r, column=1, padx=2)
            ttk.Combobox(f, textvariable=w[1], values=["awlr", "gate"], width=6, state="readonly").grid(row=r, column=2, padx=2)
            ttk.Entry(f, textvariable=w[2], width=8).grid(row=r, column=3, padx=2)
            ttk.Entry(f, textvariable=w[3], width=14).grid(row=r, column=4, padx=2)
            ttk.Entry(f, textvariable=w[4], width=18, show="*").grid(row=r, column=5, padx=2)
            self.rows.append((on, w))

        f = ttk.Frame(root)
        f.pack(fill="x", padx=8, pady=4)
        self.interval = self._entry(f, "Interval (detik)", "5", 0, 0, 6)
        self.backfill = self._entry(f, "Backfill (mis. 2h)", "0h", 0, 2, 6)
        self.btn = ttk.Button(f, text="Mulai", command=self.toggle)
        self.btn.grid(row=0, column=4, padx=8)

        f = ttk.LabelFrame(root, text="Alarm")
        f.pack(fill="x", padx=8, pady=4)
        self.al_code = tk.StringVar(value=ROWS[0][0])
        self.al_name = tk.StringVar(value="BATT_LOW")
        ttk.Entry(f, textvariable=self.al_code, width=16).grid(row=0, column=0, padx=2)
        ttk.Combobox(f, textvariable=self.al_name, values=sorted(sim.ALARM_CODES), width=16, state="readonly").grid(row=0, column=1, padx=2)
        ttk.Button(f, text="Aktifkan", command=lambda: self.runner.alarm(self.al_code.get().strip(), self.al_name.get(), True)).grid(row=0, column=2, padx=2)
        ttk.Button(f, text="Normalkan", command=lambda: self.runner.alarm(self.al_code.get().strip(), self.al_name.get(), False)).grid(row=0, column=3, padx=2)

        self.out = scrolledtext.ScrolledText(root, height=14, state="disabled")
        self.out.pack(fill="both", expand=True, padx=8, pady=4)
        root.protocol("WM_DELETE_WINDOW", self.close)
        self.poll()

    def _entry(self, parent, label, value, row, col, width):
        ttk.Label(parent, text=label).grid(row=row, column=col, sticky="e", padx=2)
        v = tk.StringVar(value=value)
        ttk.Entry(parent, textvariable=v, width=width).grid(row=row, column=col + 1, sticky="w", padx=2, pady=2)
        return v

    def toggle(self):
        if self.runner.running():
            self.runner.stop()
            return
        try:
            conn = SimpleNamespace(host=self.host.get().strip(), port=int(self.port.get()), tls=self.tls.get(),
                                   insecure=self.insecure.get(), cafile=None, prefix=self.prefix.get().strip("/ "))
            interval = float(self.interval.get())
            backfill = sim.parse_duration(self.backfill.get())
            rows = []
            for on, w in self.rows:
                if on.get() and w[0].get().strip():
                    rows.append((w[0].get().strip(), w[1].get(), float(w[2].get()), w[3].get().strip(), w[4].get()))
            if not rows or interval <= 0:
                raise ValueError("isi minimal satu stasiun dan interval > 0")
            for r in rows:
                if r[3] and not r[4]:
                    raise ValueError(f"password untuk {r[3]} kosong")
        except Exception as e:
            messagebox.showerror("Isian salah", str(e))
            return
        self.runner.start(conn, rows, interval, backfill)

    def poll(self):
        while not self.q.empty():
            self.out.configure(state="normal")
            self.out.insert("end", self.q.get() + "\n")
            self.out.see("end")
            self.out.configure(state="disabled")
        self.btn.configure(text="Berhenti" if self.runner.running() else "Mulai")
        self.root.after(200, self.poll)

    def close(self):
        self.runner.stop()
        if self.runner.thread:
            self.runner.thread.join(timeout=5)
        self.root.destroy()


if __name__ == "__main__":
    root = tk.Tk()
    App(root)
    root.mainloop()
