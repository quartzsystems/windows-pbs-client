# Builds the PBS Backup engine + service + tray into dist\.
# Run from the repo root:  powershell -ExecutionPolicy Bypass -File build-app.ps1
param(
    [string]$GoRoot = "C:\Program Files\Go",
    [string]$Arch   = "amd64"
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$dist = Join-Path $root "dist"

if (Test-Path (Join-Path $GoRoot "bin\go.exe")) {
    $env:Path = (Join-Path $GoRoot "bin") + ";" + $env:Path
}
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw "Go toolchain not found. Install it (choco install golang) or pass -GoRoot."
}

New-Item -ItemType Directory -Force $dist | Out-Null
$env:GOOS = "windows"
$env:GOARCH = $Arch

Write-Host "==> Building backup engine (console mode)..." -ForegroundColor Cyan
# The engine uses CGO (VSS). gcc/mingw must be on PATH.
$env:CGO_ENABLED = "1"
& go build -o (Join-Path $dist "proxmoxbackupgo.exe") ./directorybackup
if ($LASTEXITCODE) { throw "engine build failed" }

Write-Host "==> Building service..." -ForegroundColor Cyan
$env:CGO_ENABLED = "0"
& go build -o (Join-Path $dist "pbsbackup-service.exe") ./app/service
if ($LASTEXITCODE) { throw "service build failed" }

Write-Host "==> Building tray (no console window)..." -ForegroundColor Cyan
& go build -ldflags "-H=windowsgui" -o (Join-Path $dist "pbsbackup-tray.exe") ./app/tray
if ($LASTEXITCODE) { throw "tray build failed" }

Write-Host "`nBuilt artifacts:" -ForegroundColor Green
Get-ChildItem $dist -Filter *.exe | Select-Object Name, @{n="MB";e={[math]::Round($_.Length/1MB,1)}} | Format-Table -AutoSize
