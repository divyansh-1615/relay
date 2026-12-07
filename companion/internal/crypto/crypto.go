package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const encPrefix = "enc:v1:"

type KeyManager struct {
	keyPath string
	key     []byte // 32 bytes AES-256
	Source  string // os-keychain, keyfile
}

func NewKeyManager(keyPath string) (*KeyManager, error) {
	if key, err := loadFromOSKeyring(); err == nil && len(key) == 32 {
		return &KeyManager{keyPath: keyPath, key: key, Source: "os-keychain"}, nil
	}

	if data, err := os.ReadFile(keyPath); err == nil {
		raw, decErr := hex.DecodeString(strings.TrimSpace(string(data)))
		if decErr == nil && len(raw) == 32 {
			_ = os.Chmod(keyPath, 0o600)
			return &KeyManager{keyPath: keyPath, key: raw, Source: "keyfile"}, nil
		}
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate master key: %w", err)
	}

	if err := storeInOSKeyring(key); err == nil {
		return &KeyManager{keyPath: keyPath, key: key, Source: "os-keychain"}, nil
	}

	hexKey := hex.EncodeToString(key)
	if err := os.WriteFile(keyPath, []byte(hexKey), 0o600); err != nil {
		return nil, fmt.Errorf("write keyfile: %w", err)
	}
	return &KeyManager{keyPath: keyPath, key: key, Source: "keyfile"}, nil
}

func (km *KeyManager) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(km.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (km *KeyManager) Decrypt(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if !strings.HasPrefix(ciphertext, encPrefix) {
		return ciphertext, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, encPrefix))
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	block, err := aes.NewCipher(km.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	nonce, payload := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt: %w", err)
	}
	return string(plain), nil
}

func SHA256Hex(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func loadFromOSKeyring() ([]byte, error) {
	if os.Getenv("RELAY_DISABLE_KEYRING") == "1" {
		return nil, errors.New("keyring disabled")
	}
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("secret-tool"); err != nil {
			return nil, err
		}
		out, err := exec.Command("secret-tool", "lookup", "service", "relay", "account", "master-key").Output()
		if err != nil {
			return nil, err
		}
		return hex.DecodeString(strings.TrimSpace(string(out)))
	case "darwin":
		out, err := exec.Command("security", "find-generic-password", "-s", "relay", "-a", "master-key", "-w").Output()
		if err != nil {
			return nil, err
		}
		return hex.DecodeString(strings.TrimSpace(string(out)))
	default:
		return nil, errors.New("unsupported os keyring")
	}
}

func storeInOSKeyring(key []byte) error {
	if os.Getenv("RELAY_DISABLE_KEYRING") == "1" {
		return errors.New("keyring disabled")
	}
	hexKey := hex.EncodeToString(key)
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("secret-tool"); err != nil {
			return err
		}
		cmd := exec.Command("secret-tool", "store", "--label=Relay Master Key", "service", "relay", "account", "master-key")
		cmd.Stdin = strings.NewReader(hexKey)
		return cmd.Run()
	case "darwin":
		return exec.Command("security", "add-generic-password", "-U", "-s", "relay", "-a", "master-key", "-w", hexKey).Run()
	default:
		return errors.New("unsupported os keyring")
	}
}
