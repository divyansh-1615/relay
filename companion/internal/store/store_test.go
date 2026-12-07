package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/relay/companion/internal/crypto"
	"github.com/relay/companion/internal/db"
	"github.com/relay/companion/internal/models"
	"github.com/relay/companion/internal/store"
)

func newTestStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	t.Setenv("RELAY_DISABLE_KEYRING", "1")
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "relay.db")
	keyPath := filepath.Join(dir, "master.key")
	backupDir := filepath.Join(dir, "backups")

	km, err := crypto.NewKeyManager(keyPath)
	if err != nil {
		t.Fatalf("key manager: %v", err)
	}
	conn, err := db.Open(dbPath, backupDir)
	if err != nil {
		t.Fatalf("db open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return store.New(conn, km), dbPath
}

func TestCaptureReconciliationEncryptionAndRevisions(t *testing.T) {
	st, dbPath := newTestStore(t)

	secretPhrase := "SUPER_SECRET_CONVERSATION_TOKEN_9912"
	input := models.CaptureInput{
		ConversationID:  "conv_1",
		ConversationURL: "https://gemini.google.com/app/conv_1",
		Title:           "Trend-Mining-Pipeline",
		Workspace:       "trend-mining-pipeline",
		Coverage:        models.CoveragePartial,
		CoverageReason:  "Loaded messages only.",
		LoadedCount:     3,
		DurationMs:      42,
		AdapterVersion:  "gemini-dom-1.0",
		Messages: []models.CapturedMessage{
			{ID: "m1", Ordinal: 1, Role: "user", Text: "Goal: Ship ingestion pipeline. " + secretPhrase},
			{ID: "m2", Ordinal: 2, Role: "assistant", Text: "We ruled out MongoDB. We will use Postgres for metadata."},
			{ID: "m3", Ordinal: 3, Role: "user", Text: "Constraint: Python 3.12 only.\n```python\ndef run():\n    return 42\n```"},
		},
	}

	h, err := st.RecordCapture(input)
	if err != nil {
		t.Fatalf("RecordCapture: %v", err)
	}
	if h.Revision != 0 {
		t.Fatalf("expected revision 0 before publish, got %d", h.Revision)
	}
	if len(h.Artifacts) != 1 {
		t.Fatalf("expected 1 extracted artifact, got %d", len(h.Artifacts))
	}

	// Verify encryption at rest: raw SQLite file must NOT contain plaintext secretPhrase
	rawDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read raw db: %v", err)
	}
	if strings.Contains(string(rawDB), secretPhrase) {
		t.Fatalf("plaintext conversation text leaked into SQLite file on disk!")
	}

	// Re-capture same conversation: must not duplicate messages or artifacts
	h2, err := st.RecordCapture(input)
	if err != nil {
		t.Fatalf("RecordCapture repeat: %v", err)
	}
	if len(h2.Source) != 3 || len(h2.Artifacts) != 1 {
		t.Fatalf("repeat capture duplicated state: msgs=%d arts=%d", len(h2.Source), len(h2.Artifacts))
	}

	// Publish Revision 1
	h2.Goal = "Ship ingestion pipeline cleanly"
	pub1, err := st.PublishRevision(*h2)
	if err != nil {
		t.Fatalf("PublishRevision 1: %v", err)
	}
	if pub1.Revision != 1 {
		t.Fatalf("expected revision 1, got %d", pub1.Revision)
	}

	// Save draft edit without mutating Revision 1
	pub1.Goal = "Modified draft goal for Rev 2"
	if _, err := st.SaveDraft(*pub1); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	rev1Snap, err := st.GetRevision(pub1.ID, 1)
	if err != nil {
		t.Fatalf("GetRevision 1: %v", err)
	}
	if rev1Snap.Goal != "Ship ingestion pipeline cleanly" {
		t.Fatalf("Revision 1 was mutated by SaveDraft! got %q", rev1Snap.Goal)
	}

	// Acknowledge Revision 1
	ack, err := st.AcknowledgeRevision(pub1.ID, 1, "antigravity-test")
	if err != nil {
		t.Fatalf("AcknowledgeRevision: %v", err)
	}
	if ack.Revision != 1 {
		t.Fatalf("expected ack rev 1, got %d", ack.Revision)
	}

	// Publish Revision 2 and confirm acked_revision remains 1
	pub2, err := st.PublishRevision(*pub1)
	if err != nil {
		t.Fatalf("PublishRevision 2: %v", err)
	}
	if pub2.Revision != 2 || pub2.AckedRevision != 1 {
		t.Fatalf("expected rev=2 acked=1, got rev=%d acked=%d", pub2.Revision, pub2.AckedRevision)
	}

	// Report progress & completion
	if err := st.ReportProgress(models.ProgressReport{
		HandoffID: pub2.ID,
		Revision:  2,
		State:     "completed",
		Summary:   "All checks passed.",
		TestsRun:  []string{"go test ./..."},
	}); err != nil {
		t.Fatalf("ReportProgress: %v", err)
	}

	// Export & Delete
	exp, err := st.ExportHandoff(pub2.ID)
	if err != nil || exp["handoff"] == nil {
		t.Fatalf("ExportHandoff failed: %v", err)
	}
	if err := st.DeleteHandoff(pub2.ID); err != nil {
		t.Fatalf("DeleteHandoff: %v", err)
	}
	remaining, _ := st.ListHandoffs()
	if len(remaining) != 0 {
		t.Fatalf("expected 0 handoffs after delete, got %d", len(remaining))
	}
}
