package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const (
	AppName         = "relay"
	ProtocolVersion = "1.0"
	DefaultPort     = 47831
)

type Paths struct {
	DataDir     string
	ConfigDir   string
	LogDir      string
	BackupDir   string
	DBPath      string
	PairingPath string
	KeyPath     string
	ConfigPath  string
	PidPath     string
}

type Settings struct {
	Port                   int      `json:"port,omitempty"`
	RetentionDays          int      `json:"retention_days"`
	Paused                 bool     `json:"paused"`
	PrivacyExcludePatterns []string `json:"privacy_exclude_patterns,omitempty"`
	ExtensionID            string   `json:"extension_id,omitempty"`
	AntigravityPath        string   `json:"antigravity_mcp_config,omitempty"`
}

func ResolvePaths() (Paths, error) {
	if override := os.Getenv("RELAY_DATA_DIR"); override != "" {
		return buildPaths(override, override), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, fmt.Errorf("resolve home dir: %w", err)
	}

	var dataDir, configDir string
	switch runtime.GOOS {
	case "darwin":
		dataDir = filepath.Join(home, "Library", "Application Support", "Relay")
		configDir = dataDir
	case "windows":
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		dataDir = filepath.Join(localAppData, "Relay")
		configDir = dataDir
	default:
		xdgData := os.Getenv("XDG_DATA_HOME")
		if xdgData == "" {
			xdgData = filepath.Join(home, ".local", "share")
		}
		xdgConfig := os.Getenv("XDG_CONFIG_HOME")
		if xdgConfig == "" {
			xdgConfig = filepath.Join(home, ".config")
		}
		dataDir = filepath.Join(xdgData, AppName)
		configDir = filepath.Join(xdgConfig, AppName)
	}

	return buildPaths(dataDir, configDir), nil
}

func buildPaths(dataDir, configDir string) Paths {
	return Paths{
		DataDir:     dataDir,
		ConfigDir:   configDir,
		LogDir:      filepath.Join(dataDir, "logs"),
		BackupDir:   filepath.Join(dataDir, "backups"),
		DBPath:      filepath.Join(dataDir, "relay.db"),
		PairingPath: filepath.Join(configDir, "pairing.token"),
		KeyPath:     filepath.Join(configDir, "master.key"),
		ConfigPath:  filepath.Join(configDir, "config.json"),
		PidPath:     filepath.Join(dataDir, "relayd.pid"),
	}
}

func EnsureDirs(p Paths) error {
	for _, dir := range []string{p.DataDir, p.ConfigDir, p.LogDir, p.BackupDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create dir %s: %w", dir, err)
		}
		_ = os.Chmod(dir, 0o700)
	}
	return nil
}

func LoadOrCreatePairingToken(p Paths) (string, error) {
	data, err := os.ReadFile(p.PairingPath)
	if err == nil && len(data) >= 32 {
		return string(data), nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read pairing token: %w", err)
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate pairing token: %w", err)
	}
	token := hex.EncodeToString(raw)
	if err := os.WriteFile(p.PairingPath, []byte(token), 0o600); err != nil {
		return "", fmt.Errorf("write pairing token: %w", err)
	}
	return token, nil
}

func LoadSettings(p Paths) (Settings, error) {
	s := Settings{
		Port:          DefaultPort,
		RetentionDays: 90,
	}
	data, err := os.ReadFile(p.ConfigPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return s, fmt.Errorf("read settings: %w", err)
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("parse settings: %w", err)
	}
	if s.Port <= 0 || s.Port > 65535 {
		s.Port = DefaultPort
	}
	if s.RetentionDays <= 0 {
		s.RetentionDays = 90
	}
	return s, nil
}

func SaveSettings(p Paths, s Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	tmp := p.ConfigPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write settings temp: %w", err)
	}
	return os.Rename(tmp, p.ConfigPath)
}
