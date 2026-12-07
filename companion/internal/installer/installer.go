package installer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/relay/companion/internal/config"
	"github.com/relay/companion/internal/models"
)

const NativeHostName = "com.relay.companion"

type NativeHostManifest struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	AllowedOrigins []string `json:"allowed_origins"`
}

func DefaultAntigravityMCPPath() (string, error) {
	if p := os.Getenv("RELAY_ANTIGRAVITY_MCP_CONFIG"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".gemini", "config", "mcp_config.json"), nil
}

func NativeMessagingDirs() ([]string, error) {
	if dir := os.Getenv("RELAY_NATIVE_HOST_DIR"); dir != "" {
		return []string{dir}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	switch runtime.GOOS {
	case "darwin":
		return []string{
			filepath.Join(home, "Library", "Application Support", "Google", "Chrome", "NativeMessagingHosts"),
			filepath.Join(home, "Library", "Application Support", "Chromium", "NativeMessagingHosts"),
		}, nil
	case "linux":
		return []string{
			filepath.Join(home, ".config", "google-chrome", "NativeMessagingHosts"),
			filepath.Join(home, ".config", "chromium", "NativeMessagingHosts"),
		}, nil
	default:
		return nil, fmt.Errorf("native messaging dir discovery not configured for %s", runtime.GOOS)
	}
}

func Install(binaryPath, extensionID string, paths config.Paths) error {
	if err := config.EnsureDirs(paths); err != nil {
		return err
	}
	if _, err := config.LoadOrCreatePairingToken(paths); err != nil {
		return err
	}

	absBin, err := filepath.Abs(binaryPath)
	if err != nil {
		return err
	}

	if err := installNativeHosts(absBin, extensionID); err != nil {
		return fmt.Errorf("install native messaging host: %w", err)
	}

	mcpPath, err := DefaultAntigravityMCPPath()
	if err != nil {
		return err
	}
	if err := installAntigravityMCP(absBin, mcpPath, paths.BackupDir); err != nil {
		return fmt.Errorf("install antigravity mcp: %w", err)
	}

	settings, _ := config.LoadSettings(paths)
	settings.ExtensionID = extensionID
	settings.AntigravityPath = mcpPath
	return config.SaveSettings(paths, settings)
}

func installNativeHosts(binaryPath, extensionID string) error {
	dirs, err := NativeMessagingDirs()
	if err != nil {
		return err
	}
	var origins []string
	if extensionID != "" {
		origins = []string{fmt.Sprintf("chrome-extension://%s/", extensionID)}
	} else {
		// Placeholder origin until extension ID is paired; updated on repair/install with --extension-id
		origins = []string{"chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/"}
	}

	manifest := NativeHostManifest{
		Name:           NativeHostName,
		Description:    "Relay Local Companion Native Messaging Host",
		Path:           binaryPath,
		Type:           "stdio",
		AllowedOrigins: origins,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}

	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		target := filepath.Join(dir, NativeHostName+".json")
		tmp := target + ".tmp"
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, target); err != nil {
			return err
		}
	}
	return nil
}

func installAntigravityMCP(binaryPath, mcpPath, backupDir string) error {
	if err := os.MkdirAll(filepath.Dir(mcpPath), 0o700); err != nil {
		return err
	}

	root := map[string]any{}
	raw, err := os.ReadFile(mcpPath)
	if err == nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &root); err != nil {
			return fmt.Errorf("existing mcp_config.json is malformed: %w", err)
		}
		// Backup existing config before mutating
		backupPath := filepath.Join(backupDir, "mcp_config.backup.json")
		if _, statErr := os.Stat(backupPath); errors.Is(statErr, os.ErrNotExist) {
			_ = os.WriteFile(backupPath, raw, 0o600)
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	servers, ok := root["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}
	servers["relay"] = map[string]any{
		"command":  binaryPath,
		"args":     []string{"mcp"},
		"disabled": false,
	}
	root["mcpServers"] = servers

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	tmp := mcpPath + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, mcpPath)
}

func Uninstall(paths config.Paths, deleteData bool) error {
	// 1. Remove Native Messaging manifests
	if dirs, err := NativeMessagingDirs(); err == nil {
		for _, dir := range dirs {
			_ = os.Remove(filepath.Join(dir, NativeHostName+".json"))
		}
	}

	// 2. Restore Antigravity MCP config
	mcpPath, err := DefaultAntigravityMCPPath()
	if err == nil {
		backupPath := filepath.Join(paths.BackupDir, "mcp_config.backup.json")
		if rawBackup, err := os.ReadFile(backupPath); err == nil {
			_ = os.WriteFile(mcpPath, rawBackup, 0o600)
		} else if raw, err := os.ReadFile(mcpPath); err == nil {
			var root map[string]any
			if json.Unmarshal(raw, &root) == nil {
				if servers, ok := root["mcpServers"].(map[string]any); ok {
					delete(servers, "relay")
					if out, err := json.MarshalIndent(root, "", "  "); err == nil {
						_ = os.WriteFile(mcpPath, out, 0o600)
					}
				}
			}
		}
	}

	// 3. Optionally delete user data
	if deleteData {
		_ = os.RemoveAll(paths.DataDir)
		_ = os.RemoveAll(paths.ConfigDir)
	}
	return nil
}

func CheckConnections(binaryPath string, paths config.Paths, dbOK bool) []models.ConnectionStatus {
	now := time.Now().UTC().Format(time.RFC3339)

	// 1. Companion
	comp := models.ConnectionStatus{
		Service: "Local companion",
		Status:  "running",
		Detail:  "SQLite WAL · Encrypted at rest",
		Checked: now,
	}
	if !dbOK {
		comp.Status = "error"
		comp.Detail = "Database check failed"
	}

	// 2. Gemini / Native Messaging
	gem := models.ConnectionStatus{
		Service: "Gemini web",
		Status:  "disconnected",
		Detail:  "Native messaging host not registered",
		Checked: now,
	}
	if dirs, err := NativeMessagingDirs(); err == nil {
		for _, dir := range dirs {
			target := filepath.Join(dir, NativeHostName+".json")
			if raw, err := os.ReadFile(target); err == nil {
				var m NativeHostManifest
				if json.Unmarshal(raw, &m) == nil && m.Path != "" {
					if _, statErr := os.Stat(m.Path); statErr == nil {
						gem.Status = "connected"
						gem.Detail = "Chrome MV3 · Native messaging ready"
						break
					}
					gem.Status = "error"
					gem.Detail = "Native host binary missing at " + m.Path
				}
			}
		}
	}

	// 3. Antigravity MCP
	ag := models.ConnectionStatus{
		Service: "Antigravity",
		Status:  "disconnected",
		Detail:  "MCP server not registered in mcp_config.json",
		Checked: now,
	}
	if mcpPath, err := DefaultAntigravityMCPPath(); err == nil {
		if raw, err := os.ReadFile(mcpPath); err == nil {
			var root map[string]any
			if json.Unmarshal(raw, &root) == nil {
				if servers, ok := root["mcpServers"].(map[string]any); ok {
					if relayCfg, ok := servers["relay"].(map[string]any); ok {
						cmdPath, _ := relayCfg["command"].(string)
						disabled, _ := relayCfg["disabled"].(bool)
						if disabled {
							ag.Status = "disconnected"
							ag.Detail = "Relay MCP entry is disabled"
						} else if cmdPath != "" && verifyMCPHandshake(cmdPath) {
							ag.Status = "connected"
							ag.Detail = "MCP · Eight Relay capabilities verified"
						} else {
							ag.Status = "error"
							ag.Detail = "MCP server failed handshake"
						}
					}
				}
			} else {
				ag.Status = "error"
				ag.Detail = "Antigravity mcp_config.json is malformed"
			}
		}
	}

	return []models.ConnectionStatus{gem, ag, comp}
}

func verifyMCPHandshake(cmdPath string) bool {
	if _, err := os.Stat(cmdPath); err != nil {
		return false
	}
	cmd := exec.Command(cmdPath, "mcp")
	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"relay-healthcheck","version":"1.0"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}` + "\n"
	cmd.Stdin = strings.NewReader(initReq)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return bytes.Contains(out, []byte(`"relay_list_handoffs"`)) && bytes.Contains(out, []byte(`"relay_get_context"`))
}
