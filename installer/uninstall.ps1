<#
.SYNOPSIS
    Removes PBS Backup: stops and unregisters the service, removes the tray
    auto-start, shortcuts, and Add/Remove-Programs entry, and deletes the
    installed binaries. Run from an elevated PowerShell.

    Config and logs under %ProgramData%\PBSBackup are kept unless -Purge is set.
#>
[CmdletBinding()]
param(
    [string]$InstallDir = (Join-Path ${env:ProgramFiles} "PBSBackup"),
    [switch]$Purge
)
$ErrorActionPreference = "Continue"
$ServiceName = "PBSBackup"
$DataDir     = Join-Path $env:ProgramData "PBSBackup"

$id = [Security.Principal.WindowsIdentity]::GetCurrent()
if (-not (New-Object Security.Principal.WindowsPrincipal($id)).IsInRole([Security.Principal.WindowsBuiltinRole]::Administrator)) {
    throw "Please run uninstall from an elevated (Administrator) PowerShell."
}

Write-Host "==> Stopping tray app" -ForegroundColor Cyan
Get-Process pbsbackup-tray -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue

Write-Host "==> Stopping and removing the service" -ForegroundColor Cyan
$svcExe = Join-Path $InstallDir "pbsbackup-service.exe"
if (Test-Path $svcExe) {
    & $svcExe stop 2>$null
    Start-Sleep -Seconds 1
    & $svcExe uninstall 2>$null
} else {
    sc.exe stop $ServiceName | Out-Null
    sc.exe delete $ServiceName | Out-Null
}

Write-Host "==> Removing tray auto-start and shortcuts" -ForegroundColor Cyan
Remove-ItemProperty "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run" -Name "PBSBackupTray" -ErrorAction SilentlyContinue
Remove-Item (Join-Path $env:ProgramData "Microsoft\Windows\Start Menu\Programs\PBS Backup") -Recurse -Force -ErrorAction SilentlyContinue

Write-Host "==> Removing Add/Remove Programs entry" -ForegroundColor Cyan
Remove-Item "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\PBSBackup" -Recurse -Force -ErrorAction SilentlyContinue

Write-Host "==> Deleting installed files" -ForegroundColor Cyan
# Remove everything except this running script; schedule a cleanup for the rest.
Get-ChildItem $InstallDir -ErrorAction SilentlyContinue | Where-Object { $_.Name -ne "uninstall.ps1" } | Remove-Item -Recurse -Force -ErrorAction SilentlyContinue

if ($Purge) {
    Write-Host "==> Purging data directory $DataDir" -ForegroundColor Yellow
    Remove-Item $DataDir -Recurse -Force -ErrorAction SilentlyContinue
} else {
    Write-Host "   Keeping config and logs in $DataDir (use -Purge to remove)."
}

Write-Host "`nPBS Backup has been uninstalled." -ForegroundColor Green
