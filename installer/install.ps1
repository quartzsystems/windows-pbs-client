<#
.SYNOPSIS
    Installs PBS Backup: copies binaries to Program Files, registers and starts
    the Windows service, sets the tray app to auto-start, and adds Start-Menu
    and Add/Remove-Programs entries. Run from an elevated PowerShell.

.NOTES
    This is the zero-extra-tooling installer. The optional MSI (installer\wix)
    performs the same steps for enterprise deployment.
#>
[CmdletBinding()]
param(
    [string]$Source      = (Join-Path (Split-Path -Parent $PSScriptRoot) "dist"),
    [string]$InstallDir  = (Join-Path ${env:ProgramFiles} "PBSBackup"),
    [int]   $Port        = 8710
)
$ErrorActionPreference = "Stop"
$ServiceName = "PBSBackup"
$DataDir     = Join-Path $env:ProgramData "PBSBackup"

function Assert-Admin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $p  = New-Object Security.Principal.WindowsPrincipal($id)
    if (-not $p.IsInRole([Security.Principal.WindowsBuiltinRole]::Administrator)) {
        throw "Please run this installer from an elevated (Administrator) PowerShell."
    }
}

$required = @("proxmoxbackupgo.exe", "pbsbackup-service.exe", "pbsbackup-tray.exe")

Assert-Admin
foreach ($f in $required) {
    if (-not (Test-Path (Join-Path $Source $f))) {
        throw "Missing $f in $Source. Run build-app.ps1 first."
    }
}

Write-Host "==> Installing to $InstallDir" -ForegroundColor Cyan
New-Item -ItemType Directory -Force $InstallDir | Out-Null
foreach ($f in $required) {
    Copy-Item (Join-Path $Source $f) (Join-Path $InstallDir $f) -Force
}

Write-Host "==> Preparing data directory $DataDir" -ForegroundColor Cyan
New-Item -ItemType Directory -Force $DataDir | Out-Null
New-Item -ItemType Directory -Force (Join-Path $DataDir "logs") | Out-Null
New-Item -ItemType Directory -Force (Join-Path $DataDir "work") | Out-Null
Set-Content -Path (Join-Path $DataDir "api-port") -Value $Port -Encoding ascii -NoNewline
# The service generates the API token on first start if absent.

Write-Host "==> Registering the Windows service" -ForegroundColor Cyan
$svc = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
if ($svc) {
    Write-Host "   service already present; stopping to update binaries"
    & (Join-Path $InstallDir "pbsbackup-service.exe") stop 2>$null
    Start-Sleep -Seconds 1
} else {
    & (Join-Path $InstallDir "pbsbackup-service.exe") install
    if ($LASTEXITCODE) { throw "service install failed" }
}
& (Join-Path $InstallDir "pbsbackup-service.exe") start
if ($LASTEXITCODE) { throw "service start failed" }

Write-Host "==> Configuring tray auto-start for the current user" -ForegroundColor Cyan
$runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
Set-ItemProperty -Path $runKey -Name "PBSBackupTray" -Value ('"{0}"' -f (Join-Path $InstallDir "pbsbackup-tray.exe"))

Write-Host "==> Creating Start-Menu shortcut" -ForegroundColor Cyan
$startMenu = Join-Path $env:ProgramData "Microsoft\Windows\Start Menu\Programs\PBS Backup"
New-Item -ItemType Directory -Force $startMenu | Out-Null
$ws = New-Object -ComObject WScript.Shell
$lnk = $ws.CreateShortcut((Join-Path $startMenu "PBS Backup (Tray).lnk"))
$lnk.TargetPath = (Join-Path $InstallDir "pbsbackup-tray.exe")
$lnk.Save()

Write-Host "==> Registering Add/Remove Programs entry" -ForegroundColor Cyan
$unKey = "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\PBSBackup"
New-Item -Path $unKey -Force | Out-Null
Set-ItemProperty $unKey DisplayName    "PBS Backup"
Set-ItemProperty $unKey DisplayVersion "1.0.0"
Set-ItemProperty $unKey Publisher      "PBS Backup"
Set-ItemProperty $unKey InstallLocation $InstallDir
Set-ItemProperty $unKey UninstallString ('powershell -ExecutionPolicy Bypass -File "{0}"' -f (Join-Path $InstallDir "uninstall.ps1"))
Copy-Item (Join-Path $PSScriptRoot "uninstall.ps1") (Join-Path $InstallDir "uninstall.ps1") -Force

Write-Host "==> Launching the tray app" -ForegroundColor Cyan
Start-Process (Join-Path $InstallDir "pbsbackup-tray.exe")

Write-Host "`nDone. Dashboard: http://127.0.0.1:$Port  (open it from the tray icon)" -ForegroundColor Green
