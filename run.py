"""Jalankan AWLR sekali perintah: python run.py
Docker (DB + MQTT) -> build -> simulator di latar -> server http://localhost:8080
Opsi: --demo (isi data contoh sekali), --no-sim (tanpa simulator). Ctrl+C untuk berhenti.
"""
import os, shutil, subprocess, sys

os.chdir(os.path.dirname(os.path.abspath(__file__)))
args = sys.argv[1:]
exe = os.path.join("bin", "awlr.exe" if os.name == "nt" else "awlr")
sim = os.path.join("bin", "simulator.exe" if os.name == "nt" else "simulator")


def run(*cmd):
    if subprocess.call(cmd) != 0:
        sys.exit(f"Gagal: {' '.join(cmd)}")


if not os.path.exists(".env"):
    shutil.copy(".env.example", ".env")
    print(".env dibuat dari .env.example")

print("== Docker: PostgreSQL + MQTT ==")
run("docker", "compose", "-f", "docker-compose.dev.yml", "up", "-d")

if shutil.which("go"):
    print("== Build ==")
    run("go", "build", "-o", exe, "./cmd/awlr")
    run("go", "build", "-o", sim, "./cmd/simulator")
elif not os.path.exists(exe):
    sys.exit("Go tidak ada dan bin/awlr.exe belum ada. Pasang Go dulu.")

if "--demo" in args:
    run(exe, "demo")

simproc = None
if "--no-sim" not in args and os.path.exists(sim):
    simproc = subprocess.Popen([sim, "-interval", "5s"])

print("== Server jalan di http://localhost:8080 (Ctrl+C untuk berhenti) ==")
try:
    subprocess.call([exe])
except KeyboardInterrupt:
    pass
finally:
    if simproc:
        simproc.terminate()
