package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DefaultPort is the loopback port the API/dashboard listens on when no
// api-port file is present.
const DefaultPort = 8710

// EngineExeName is the backup engine binary bundled alongside the service.
const EngineExeName = "proxmoxbackupgo.exe"

// EnginePath resolves the backup engine executable:
//  1. the PBSBACKUP_ENGINE environment variable, if it points to a real file;
//  2. proxmoxbackupgo.exe next to the running executable (install layout);
//  3. the bare name, resolved via PATH as a last resort.
func EnginePath() string {
	if env := os.Getenv("PBSBACKUP_ENGINE"); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env
		}
	}
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), EngineExeName)
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return EngineExeName
}

// LoadOrCreateToken returns the loopback API token, generating and persisting a
// new one (0600) if the token file is absent or empty.
func LoadOrCreateToken() (string, error) {
	if b, err := os.ReadFile(TokenPath()); err == nil {
		if t := strings.TrimSpace(string(b)); t != "" {
			return t, nil
		}
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	if err := os.MkdirAll(DataDir(), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(TokenPath(), []byte(token), 0o600); err != nil {
		return "", err
	}
	return token, nil
}

// LoadToken returns the persisted token without creating one (used by the tray).
func LoadToken() (string, error) {
	b, err := os.ReadFile(TokenPath())
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// LoadPort returns the persisted API port, or DefaultPort if unset/invalid.
func LoadPort() int {
	b, err := os.ReadFile(PortPath())
	if err != nil {
		return DefaultPort
	}
	if p, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && p > 0 && p < 65536 {
		return p
	}
	return DefaultPort
}
