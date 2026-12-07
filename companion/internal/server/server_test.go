package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/relay/companion/internal/config"
	"github.com/relay/companion/internal/crypto"
	"github.com/relay/companion/internal/db"
	"github.com/relay/companion/internal/logging"
	"github.com/relay/companion/internal/server"
	"github.com/relay/companion/internal/store"
)

func TestServerSecurityAndEmptyState(t *testing.T) {
	t.Setenv("RELAY_DISABLE_KEYRING", "1")
	dir := t.TempDir()
	paths := config.Paths{
		DataDir:     dir,
		ConfigDir:   dir,
		LogDir:      filepath.Join(dir, "logs"),
		BackupDir:   filepath.Join(dir, "backups"),
		DBPath:      filepath.Join(dir, "relay.db"),
		PairingPath: filepath.Join(dir, "pairing.token"),
		KeyPath:     filepath.Join(dir, "master.key"),
		ConfigPath:  filepath.Join(dir, "config.json"),
	}
	_ = config.EnsureDirs(paths)
	token, _ := config.LoadOrCreatePairingToken(paths)
	km, _ := crypto.NewKeyManager(paths.KeyPath)
	conn, _ := db.Open(paths.DBPath, paths.BackupDir)
	defer conn.Close()
	lg, _ := logging.New(paths.LogDir, "srv-test")
	defer lg.Close()

	srv := server.New(store.New(conn, km), lg, paths, token, 47831, "/bin/true")
	h := srv.Handler()

	// 1. DNS rebinding Host rejection
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Host = "evil.example.com:47831"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for evil Host, got %d", rec.Code)
	}

	// 2. Cross-origin CSRF rejection
	req = httptest.NewRequest(http.MethodPost, "/api/handoffs/draft", strings.NewReader("{}"))
	req.Host = "127.0.0.1:47831"
	req.Header.Set("Origin", "https://attacker.com")
	req.Header.Set("X-Relay-Token", token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin, got %d", rec.Code)
	}

	// 3. Missing pairing token -> 401
	req = httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	req.Host = "127.0.0.1:47831"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 4. Genuine empty state on clean install + no wildcard CORS
	req = httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	req.Host = "127.0.0.1:47831"
	req.Header.Set("X-Relay-Token", token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") == "*" {
		t.Fatalf("wildcard CORS header must not be present")
	}
	var body struct {
		Handoffs []any `json:"handoffs"`
		Activity []any `json:"activity"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode bootstrap: %v", err)
	}
	if len(body.Handoffs) != 0 || len(body.Activity) != 0 {
		t.Fatalf("clean install must have 0 handoffs and 0 activity, got %d/%d", len(body.Handoffs), len(body.Activity))
	}
}
