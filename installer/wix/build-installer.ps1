# Builds dist\PBSBackup.msi from the WiX authoring.
# Requires the .NET SDK. The script installs the WiX .NET tool on demand.
#   powershell -ExecutionPolicy Bypass -File installer\wix\build-installer.ps1
param(
    [string]$BinDir = (Join-Path (Split-Path -Parent (Split-Path -Parent $PSScriptRoot)) "dist"),
    [string]$Out    = (Join-Path (Split-Path -Parent (Split-Path -Parent $PSScriptRoot)) "dist\PBSBackup.msi")
)
$ErrorActionPreference = "Stop"

if (-not (Get-Command dotnet -ErrorAction SilentlyContinue)) {
    throw "The .NET SDK is required to build the MSI. Install it (choco install dotnet-sdk) then re-run."
}
try { dotnet --version | Out-Null }
catch { throw "Only the .NET runtime was found; the .NET *SDK* is required (choco install dotnet-sdk)." }

if (-not (Get-Command wix -ErrorAction SilentlyContinue)) {
    # Pin to WiX v5: v6/v7 require accepting the paid Open Source Maintenance
    # Fee EULA, while v5 is free and uses the same v4 schema this authoring targets.
    Write-Host "==> Installing the WiX v5 .NET tool (global)..." -ForegroundColor Cyan
    dotnet tool install --global wix --version 5.0.2
    $env:Path += ";$env:USERPROFILE\.dotnet\tools"
}

foreach ($f in @("proxmoxbackupgo.exe","pbsbackup-service.exe","pbsbackup-tray.exe")) {
    if (-not (Test-Path (Join-Path $BinDir $f))) { throw "Missing $f in $BinDir. Run build-app.ps1 first." }
}

$wxs = Join-Path $PSScriptRoot "pbsbackup.wxs"
$BinDir = (Resolve-Path $BinDir).Path
Write-Host "==> wix build -> $Out" -ForegroundColor Cyan
wix build $wxs -arch x64 -d "BinDir=$BinDir" -o $Out
Write-Host "`nBuilt $Out" -ForegroundColor Green
