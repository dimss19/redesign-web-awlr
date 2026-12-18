@echo off
rem Klik 2x untuk menjalankan server (sekali jalan). Argumen diteruskan, contoh: run.bat -Demo -Simulator
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0run.ps1" %*
pause
