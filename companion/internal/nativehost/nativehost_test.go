package nativehost_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/relay/companion/internal/config"
	"github.com/relay/companion/internal/crypto"
	"github.com/relay/companion/internal/db"
	"github.com/relay/companion/internal/logging"
	"github.com/relay/companion/internal/nativehost"
	"github.com/relay/companion/internal/store"
)

func frameRequest(t *testing.T, req nativehost.Request) []byte {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	var buf bytes.Buffer
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(b)))
	buf.Write(lenBuf[:])
	buf.Write(b)
	return buf.Bytes()
}

func readResponse(t *testing.T, r *bytes.Buffer) nativehost.Response {
	t.Helper()
	var lenBuf [4]byte
	if _, err := r.Read(lenBuf[:]); err != nil {
		t.Fatalf("read response len: %v", err)
	}
	n := binary.LittleEndian.Uint32(lenBuf[:])
	payload := make([]byte, n)
	if _, err := r.Read(payload); err != nil {
		t.Fatalf("read response payload: %v", err)
	}
	var resp nativehost.Response
	if err := json.Unmarshal(payload, &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	return resp
}

func TestNativeHostPingPauseAndCapture(t *testing.T) {
	t.Setenv("RELAY_DISABLE_KEYRING", "1")
	dir := t.TempDir()
	paths := config.Paths{
		DataDir:    dir,
		ConfigDir:  dir,
		LogDir:     filepath.Join(dir, "logs"),
		BackupDir:  filepath.Join(dir, "backups"),
		DBPath:     filepath.Join(dir, "relay.db"),
		KeyPath:    filepath.Join(dir, "master.key"),
		ConfigPath: filepath.Join(dir, "config.json"),
		PidPath:    filepath.Join(dir, "relayd.pid"),
	}

	km, err := crypto.NewKeyManager(paths.KeyPath)
	if err != nil {
		t.Fatalf("key manager: %v", err)
	}
	conn, err := db.Open(paths.DBPath, paths.BackupDir)
	if err != nil {
		t.Fatalf("db open: %v", err)
	}
	defer conn.Close()
	lg, _ := logging.New(paths.LogDir, "test")
	defer lg.Close()
	st := store.New(conn, km)

	var in bytes.Buffer
	in.Write(frameRequest(t, nativehost.Request{
		ProtocolVersion: config.ProtocolVersion,
		Action:          "ping",
		RequestID:       "r1",
	}))
	in.Write(frameRequest(t, nativehost.Request{
		ProtocolVersion: config.ProtocolVersion,
		Action:          "set_paused",
		RequestID:       "r2",
		Payload:         json.RawMessage(`{"paused":true}`),
	}))
	in.Write(frameRequest(t, nativehost.Request{
		ProtocolVersion: config.ProtocolVersion,
		Action:          "capture_handoff",
		RequestID:       "r3",
		Payload:         json.RawMessage(`{"conversation_id":"c1","title":"Test","coverage":"COMPLETE","loaded_count":1,"messages":[{"id":"m1","ordinal":1,"role":"user","text":"hello"}]}`),
	}))

	var out bytes.Buffer
	if err := nativehost.ServeWithPaths(&in, &out, st, lg, paths); err != nil {
		t.Fatalf("ServeWithPaths: %v", err)
	}

	r1 := readResponse(t, &out)
	if !r1.OK {
		t.Fatalf("ping failed: %+v", r1)
	}
	r2 := readResponse(t, &out)
	if !r2.OK {
		t.Fatalf("set_paused failed: %+v", r2)
	}
	r3 := readResponse(t, &out)
	if !r3.OK {
		t.Fatalf("paused capture failed: %+v", r3)
	}
	dataMap, _ := r3.Data.(map[string]any)
	if skipped, _ := dataMap["skipped"].(bool); !skipped {
		t.Fatalf("expected paused capture to be skipped, got %+v", r3.Data)
	}
}

func TestNativeHostGetReturnContext(t *testing.T) {
	t.Setenv("RELAY_DISABLE_KEYRING", "1")
	dir := t.TempDir()
	paths := config.Paths{
		DataDir:    dir,
		ConfigDir:  dir,
		LogDir:     filepath.Join(dir, "logs"),
		BackupDir:  filepath.Join(dir, "backups"),
		DBPath:     filepath.Join(dir, "relay.db"),
		KeyPath:    filepath.Join(dir, "master.key"),
		ConfigPath: filepath.Join(dir, "config.json"),
		PidPath:    filepath.Join(dir, "relayd.pid"),
	}

	km, _ := crypto.NewKeyManager(paths.KeyPath)
	conn, _ := db.Open(paths.DBPath, paths.BackupDir)
	defer conn.Close()
	lg, _ := logging.New(paths.LogDir, "test")
	defer lg.Close()
	st := store.New(conn, km)

	var in bytes.Buffer
	in.Write(frameRequest(t, nativehost.Request{
		ProtocolVersion: config.ProtocolVersion,
		Action:          "get_return_context",
		RequestID:       "r_ret",
		Payload:         json.RawMessage(`{"conversation_id":"nonexistent"}`),
	}))
	var out bytes.Buffer
	if err := nativehost.ServeWithPaths(&in, &out, st, lg, paths); err != nil {
		t.Fatalf("ServeWithPaths: %v", err)
	}
	resp := readResponse(t, &out)
	if !resp.OK {
		t.Fatalf("get_return_context failed: %+v", resp)
	}
}
