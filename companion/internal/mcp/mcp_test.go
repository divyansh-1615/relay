package mcp_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/relay/companion/internal/crypto"
	"github.com/relay/companion/internal/db"
	"github.com/relay/companion/internal/logging"
	"github.com/relay/companion/internal/mcp"
	"github.com/relay/companion/internal/models"
	"github.com/relay/companion/internal/store"
)

func TestMCPEndToEndTools(t *testing.T) {
	t.Setenv("RELAY_DISABLE_KEYRING", "1")
	dir := t.TempDir()
	km, _ := crypto.NewKeyManager(filepath.Join(dir, "master.key"))
	conn, _ := db.Open(filepath.Join(dir, "relay.db"), filepath.Join(dir, "backups"))
	defer conn.Close()
	lg, _ := logging.New(filepath.Join(dir, "logs"), "test")
	defer lg.Close()

	st := store.New(conn, km)
	h, err := st.RecordCapture(models.CaptureInput{
		ConversationID: "conv_mcp",
		Title:          "MCP-Test",
		Workspace:      "mcp-test",
		Coverage:       models.CoverageComplete,
		LoadedCount:    1,
		AdapterVersion: "gemini-dom-1.0",
		Messages: []models.CapturedMessage{
			{ID: "m1", Ordinal: 1, Role: "user", Text: "Goal: Test MCP.\n```sql\nSELECT 1;\n```"},
		},
	})
	if err != nil {
		t.Fatalf("RecordCapture: %v", err)
	}
	h.Goal = "Test MCP end to end"
	pub, err := st.PublishRevision(*h)
	if err != nil {
		t.Fatalf("PublishRevision: %v", err)
	}

	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"relay_list_handoffs","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"relay_get_context","arguments":{"handoff_id":"` + pub.ID + `"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"relay_acknowledge_revision","arguments":{"handoff_id":"` + pub.ID + `","revision":1,"consumer_id":"ag-test"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"relay_get_artifact","arguments":{"handoff_id":"` + pub.ID + `","artifact_ref":"` + pub.Artifacts[0].Hash + `"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"relay_resolve_workspace","arguments":{"workspace":"/home/dev/mcp-test"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"relay_sync_context","arguments":{"workspace":"/home/dev/mcp-test","known_revision":1,"current_task":"test mcp"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	srv := mcp.NewServer(st, lg)
	if err := srv.Serve(strings.NewReader(reqs), &out); err != nil {
		t.Fatalf("mcp.Serve: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 8 {
		t.Fatalf("expected 8 JSON-RPC responses, got %d: %s", len(lines), out.String())
	}
	for i, line := range lines {
		var resp map[string]any
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("line %d invalid json: %v", i, err)
		}
		if resp["error"] != nil {
			t.Fatalf("line %d unexpected rpc error: %v", i, resp["error"])
		}
	}

	// Test HTTP MCP connector endpoint (POST /mcp) with relay_steer_antigravity & relay_get_antigravity_status
	hnd := srv.Handler("secret-tok")
	ts := httptest.NewServer(hnd)
	defer ts.Close()

	reqBody := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"relay_steer_antigravity","arguments":{"workspace":"/home/dev/mcp-test","directive":"We will use SQLite WAL only."}}}`
	httpReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(reqBody))
	httpReq.Header.Set("Authorization", "Bearer secret-tok")
	httpReq.Header.Set("Content-Type", "application/json")
	httpResp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatalf("http mcp post: %v", err)
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from /mcp, got %d", httpResp.StatusCode)
	}
}
