# PBS Backup for Windows — Desktop App

A Windows desktop wrapper around the `proxmoxbackupgo.exe` engine in this repo.
It adds **multiple named backup jobs**, a **scheduler**, a **Windows service**
that runs jobs unattended, a **system-tray** status icon, and a **local web
dashboard** to manage everything.

The backup engine itself is reused as-is (invoked as a subprocess with a
generated `-config` file); this app only adds orchestration and UI.

## Components

| Binary | What it is |
| --- | --- |
| `proxmoxbackupgo.exe` | The existing backup engine (built from `./directorybackup`). |
| `pbsbackup-service.exe` | Windows service: scheduler + job runner + HTTP dashboard on `127.0.0.1:8710`. Runs as **LocalSystem** so VSS and in-use system files work for scheduled runs. |
| `pbsbackup-tray.exe` | User-session tray icon: status, run-a-job, pause/resume, open dashboard. Thin client of the service API. |

State lives in `%ProgramData%\PBSBackup\`:

```
jobs.json      backup jobs (PBS secrets encrypted at rest via Windows DPAPI)
api-token      loopback API token (generated on first service start)
api-port       dashboard port (default 8710)
logs\          per-run engine logs
work\          transient per-run engine configs (deleted after each run)
```

## Architecture

```
pbsbackup-service.exe (LocalSystem)                pbsbackup-tray.exe (user)
  ├─ scheduler (cron)  ──triggers──┐                 ├─ polls /api/status
  ├─ runner  ──spawns──> proxmoxbackupgo.exe -config job.json
  ├─ jobs.json store (DPAPI secrets)                 ├─ Run / Pause actions
  └─ HTTP API + web dashboard  <───── 127.0.0.1 (token) ─────┘
                              ▲
                     browser dashboard
```

Why the service (not the tray) owns scheduling and runs backups: scheduled runs
need LocalSystem privileges (VSS, locked files), the service is always up
(auto-start at boot), and a single scheduler owner prevents double-runs. The
runner enforces one backup at a time; the engine's own process lock is a second
line of defense.

## Build

Prerequisites: **Go 1.25+** and **MinGW gcc** (the engine uses CGO for VSS).

```powershell
# from the repo root
powershell -ExecutionPolicy Bypass -File build-app.ps1
# -> dist\proxmoxbackupgo.exe, dist\pbsbackup-service.exe, dist\pbsbackup-tray.exe
```

## Install

### Simple installer (no extra tooling)

```powershell
# elevated PowerShell, from the repo root
powershell -ExecutionPolicy Bypass -File installer\install.ps1
```

This copies the binaries to `Program Files\PBSBackup`, registers and starts the
service, auto-starts the tray on login, and adds Start-Menu / Add-Remove-Programs
entries. Uninstall with `installer\uninstall.ps1` (add `-Purge` to also delete
config and logs).

### MSI (enterprise deployment)

`installer\wix\pbsbackup.wxs` builds an MSI performing the same steps. It needs
the .NET SDK + the WiX tool:

```powershell
powershell -ExecutionPolicy Bypass -File installer\wix\build-installer.ps1
# -> dist\PBSBackup.msi
```

## Use

1. Click the tray icon → **Open Dashboard** (or browse to `http://127.0.0.1:8710`
   — the tray link carries the API token).
2. **+ New job**: enter the PBS URL, datastore, auth id/secret, cert fingerprint,
   the folder to back up, and a schedule (Manual / Hourly / Daily / Weekly /
   custom cron). Use **Test connection** to verify credentials before saving.
3. **Run** a job on demand, watch live progress, and open per-run **Logs**.
4. **Pause schedule** from the tray or dashboard to suspend scheduled runs
   (manual runs still work).

## Development

```powershell
# run the service in the foreground with logs, no install required
dist\pbsbackup-service.exe debug
# point at a stand-in engine while iterating on the UI/scheduler:
$env:PBSBACKUP_ENGINE = "C:\path\to\fakeengine.exe"
```

Service subcommands: `install`, `uninstall`, `start`, `stop`, `debug`.

Tests: `cd app; go test ./...` (config round-trip + DPAPI, runner stdout/exit-code
parsing against a fake engine, cron schedule computation).

## Note on the one engine change

The engine previously exited `0` even when a backup failed (the error only went
into the notification mail). For a scheduler that must know success/failure,
`directorybackup/main.go` now captures the backup error, prints
`BACKUP FAILED: …` to stderr, and exits non-zero — after still sending the mail.
This is the only modification to the original engine.

## Security notes

- The API binds to `127.0.0.1` only and requires a token header on `/api/*`,
  which also blocks cross-site requests from browsers.
- PBS secrets and SMTP passwords are encrypted at rest with Windows DPAPI
  (machine scope): `jobs.json` is useless if copied to another machine.
- Known limitation: the token file under `%ProgramData%` is readable by the
  tray's user, so the token protects against remote/cross-site access but does
  not fully isolate different interactive local users. Adequate for a
  single-user desktop; hardening (per-user ACL / named-pipe IPC) is future work.

## Not yet included (possible next steps)

- Full-machine (`machinebackup`) and restore (`nbd`) tooling in the GUI.
- SMTP notification editing in the dashboard (the engine supports it; jobs.json
  accepts an `smtp` block today).
- Encryption of backups (engine feature).
