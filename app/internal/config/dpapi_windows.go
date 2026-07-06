//go:build windows

package config

import (
	"encoding/base64"
	"fmt"
	"syscall"
	"unsafe"
)

// secretPrefix marks a stored value as DPAPI-encrypted (base64 of the blob).
const secretPrefix = "dpapi:"

var (
	crypt32              = syscall.NewLazyDLL("crypt32.dll")
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtect    = crypt32.NewProc("CryptProtectData")
	procCryptUnprotect  = crypt32.NewProc("CryptUnprotectData")
	procLocalFree       = kernel32.NewProc("LocalFree")
)

// cryptProtectLocalMachine encrypts under the machine key so any process on
// this host (including the LocalSystem service) can decrypt, but the blob is
// useless if jobs.json is copied to another machine.
const cryptProtectLocalMachine = 0x4

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func newBlob(b []byte) dataBlob {
	if len(b) == 0 {
		return dataBlob{}
	}
	return dataBlob{cbData: uint32(len(b)), pbData: &b[0]}
}

func (b *dataBlob) bytes() []byte {
	out := make([]byte, b.cbData)
	copy(out, unsafe.Slice(b.pbData, b.cbData))
	return out
}

// encryptSecret returns a storable, DPAPI-encrypted representation of plain.
// An empty input yields an empty string (nothing to protect).
func encryptSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	in := newBlob([]byte(plain))
	var out dataBlob
	r, _, err := procCryptProtect.Call(
		uintptr(unsafe.Pointer(&in)),
		0, 0, 0, 0,
		cryptProtectLocalMachine,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return "", fmt.Errorf("CryptProtectData: %w", err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return secretPrefix + base64.StdEncoding.EncodeToString(out.bytes()), nil
}

// decryptSecret reverses encryptSecret. Values without the marker prefix are
// assumed to be plaintext (e.g. migrated/hand-edited config) and returned as-is.
func decryptSecret(stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if len(stored) < len(secretPrefix) || stored[:len(secretPrefix)] != secretPrefix {
		return stored, nil
	}
	raw, err := base64.StdEncoding.DecodeString(stored[len(secretPrefix):])
	if err != nil {
		return "", fmt.Errorf("decode secret: %w", err)
	}
	in := newBlob(raw)
	var out dataBlob
	r, _, err := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(&in)),
		0, 0, 0, 0,
		cryptProtectLocalMachine,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return "", fmt.Errorf("CryptUnprotectData: %w", err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return string(out.bytes()), nil
}

// isEncrypted reports whether stored is already an encrypted blob.
func isEncrypted(stored string) bool {
	return len(stored) >= len(secretPrefix) && stored[:len(secretPrefix)] == secretPrefix
}
