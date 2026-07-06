//go:build !windows

package config

import "encoding/base64"

// secretPrefix marks a stored value as "encrypted". On non-Windows platforms
// (used only for cross-platform development and tests) there is no DPAPI, so we
// only obfuscate with base64. Production targets are Windows.
const secretPrefix = "b64:"

func encryptSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	return secretPrefix + base64.StdEncoding.EncodeToString([]byte(plain)), nil
}

func decryptSecret(stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if !isEncrypted(stored) {
		return stored, nil
	}
	raw, err := base64.StdEncoding.DecodeString(stored[len(secretPrefix):])
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func isEncrypted(stored string) bool {
	return len(stored) >= len(secretPrefix) && stored[:len(secretPrefix)] == secretPrefix
}
