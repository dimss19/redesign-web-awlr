# Sekali jalan: Docker (DB+MQTT) -> build -> server di http://localhost:8080
# Pakai: .\run.ps1            server saja
#        .\run.ps1 -Demo     + data contoh (sekali saja)
#        .\run.ps1 -Simulator + simulator perangkat di jendela baru
param([switch]$Demo, [switch]$Simulator)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

if (-not (Get-Command docker -ErrorAction SilentlyContinue)) { throw 'Docker belum terpasang / tidak ada di PATH.' }
if (-not (docker info 2>$null)) { throw 'Docker belum jalan. Buka Docker Desktop dulu, lalu ulangi.' }

if (-not (Test-Path .env)) {
    Copy-Item .env.example .env
    Write-Warning '.env baru dibuat dari .env.example. Isi AWLR_ADMIN_PASSWORD bila ingin password admin tetap.'
}

Write-Host '== Docker: PostgreSQL + MQTT ==' -ForegroundColor Cyan
docker compose -f docker-compose.dev.yml up -d
if ($LASTEXITCODE) { throw 'docker compose gagal.' }

$exe = 'bin\awlr.exe'
if (Get-Command go -ErrorAction SilentlyContinue) {
    Write-Host '== Build ==' -ForegroundColor Cyan
    go build -o $exe ./cmd/awlr
    if ($LASTEXITCODE) { throw 'go build awlr gagal.' }
    if ($Simulator) {
        go build -o bin\simulator.exe ./cmd/simulator
        if ($LASTEXITCODE) { throw 'go build simulator gagal.' }
    }
} elseif (-not (Test-Path $exe)) {
    throw 'Go tidak ada di PATH dan bin\awlr.exe belum ada. Pasang Go 1.27+ dulu.'
}

if ($Demo) { & $exe demo; if ($LASTEXITCODE) { throw 'demo gagal.' } }

if ($Simulator) {
    Start-Process powershell -ArgumentList '-NoExit', '-Command', "Set-Location '$PSScriptRoot'; .\bin\simulator.exe -backfill 48h -interval 5s"
}

Write-Host '== Server jalan di http://localhost:8080 (Ctrl+C untuk berhenti) ==' -ForegroundColor Green
& $exe
