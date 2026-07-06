// Package config defines the persistent job model for PBS Backup, loads and
// saves jobs.json, and encrypts secrets at rest with Windows DPAPI.
package config

import (
	"os"
	"path/filepath"
)

// AppDirName is the folder created under %ProgramData% (and used as a fallback
// elsewhere) that holds all persistent state for the app.
const AppDirName = "PBSBackup"

// DataDir returns the base directory for persistent app state.
//
// On Windows this is %ProgramData%\PBSBackup so that the LocalSystem service
// and the interactive tray user share the same location. If the environment
// variable is missing (or on other platforms, used only for dev/tests) it
// falls back to the user config dir.
func DataDir() string {
	if pd := os.Getenv("ProgramData"); pd != "" {
		return filepath.Join(pd, AppDirName)
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, AppDirName)
	}
	return filepath.Join(os.TempDir(), AppDirName)
}

// JobsPath is the path to jobs.json.
func JobsPath() string { return filepath.Join(DataDir(), "jobs.json") }

// LogsDir is where per-run engine logs are written.
func LogsDir() string { return filepath.Join(DataDir(), "logs") }

// WorkDir holds transient per-run engine config files (with decrypted secrets).
func WorkDir() string { return filepath.Join(DataDir(), "work") }

// TokenPath is the file holding the loopback API token generated at install.
func TokenPath() string { return filepath.Join(DataDir(), "api-token") }

// PortPath is the file holding the port the API listens on.
func PortPath() string { return filepath.Join(DataDir(), "api-port") }

// EnsureDirs creates the data, logs and work directories if missing.
func EnsureDirs() error {
	for _, d := range []string{DataDir(), LogsDir(), WorkDir()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}
