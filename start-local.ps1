# DataProof Safe Local Startup Script
# Preserves existing PostgreSQL databases and Docker volumes (never uses -v or --force-recreate).
$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $MyInvocation.MyCommand.Path

Write-Host "=== DataProof Local Services Startup ===" -ForegroundColor Cyan

# 1. Check PostgreSQL on port 5433 (Docker Compose)
$pgListening = Get-NetTCPConnection -LocalPort 5433 -State Listen -ErrorAction SilentlyContinue
if (-not $pgListening) {
    Write-Host "[1/3] Starting existing PostgreSQL container (port 5433)..." -ForegroundColor Yellow
    Push-Location $Root
    try {
        docker compose up -d --no-recreate dataproof-postgres
    } finally {
        Pop-Location
    }
} else {
    Write-Host "[1/3] PostgreSQL already listening on port 5433." -ForegroundColor Green
}

# 2. Start Go Backend (port 5001)
$beListening = Get-NetTCPConnection -LocalPort 5001 -State Listen -ErrorAction SilentlyContinue
if (-not $beListening) {
    Write-Host "[2/3] Starting Go Backend on port 5001..." -ForegroundColor Yellow
    Start-Process -FilePath "powershell" -ArgumentList "-NoExit", "-Command", "cd '$Root\go-backend'; go run main.go"
} else {
    Write-Host "[2/3] Go Backend already listening on port 5001." -ForegroundColor Green
}

# 3. Start React Frontend (port 3000)
$feListening = Get-NetTCPConnection -LocalPort 3000 -State Listen -ErrorAction SilentlyContinue
if (-not $feListening) {
    Write-Host "[3/3] Starting React Frontend on port 3000..." -ForegroundColor Yellow
    Start-Process -FilePath "powershell" -ArgumentList "-NoExit", "-Command", "cd '$Root\frontend'; npm start"
} else {
    Write-Host "[3/3] Frontend already listening on port 3000." -ForegroundColor Green
}

Write-Host "Startup sequence complete." -ForegroundColor Cyan
