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
	if h.Revision != 1 {
		t.Fatalf("expected automatic head revision 1, got %d", h.Revision)
	}
	if len(h.Artifacts) != 1 {
		t.Fatalf("expected 1 extracted artifact, got %d", len(h.Artifacts))
	}
	// Assistant proposal in m2 ("We will use Postgres for metadata") must NOT be promoted to active Decisions without explicit user acceptance.
	if len(h.Decisions) != 0 {
		t.Fatalf("assistant proposal leaked into active decisions: %v", h.Decisions)
	}
	if len(h.ProposedItems) == 0 {
		t.Fatalf("expected assistant proposal in ProposedItems")
	}

	// Verify encryption at rest: raw SQLite file must NOT contain plaintext secretPhrase
	rawDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read raw db: %v", err)
	}
	if strings.Contains(string(rawDB), secretPhrase) {
		t.Fatalf("plaintext conversation text leaked into SQLite file on disk!")
	}

	// Re-capture same conversation: must be idempotent (revision stays 1, no duplicate messages/artifacts)
	h2, err := st.RecordCapture(input)
	if err != nil {
		t.Fatalf("RecordCapture repeat: %v", err)
	}
	if h2.Revision != 1 || len(h2.Source) != 3 || len(h2.Artifacts) != 1 {
		t.Fatalf("repeat capture not idempotent: rev=%d msgs=%d arts=%d", h2.Revision, len(h2.Source), len(h2.Artifacts))
	}

	// Acknowledge Revision 1
	ack, err := st.AcknowledgeRevision(h2.ID, 1, "antigravity-test")
	if err != nil {
		t.Fatalf("AcknowledgeRevision: %v", err)
	}
	if ack.Revision != 1 {
		t.Fatalf("expected ack rev 1, got %d", ack.Revision)
	}

	// New user message advances head to Revision 2 automatically while acked_revision remains 1
	input.Messages = append(input.Messages, models.CapturedMessage{
		ID: "m4", Ordinal: 4, Role: "user", Text: "Sounds good, confirmed, we will use PostgreSQL.",
	})
	input.LoadedCount = 4
	pub2, err := st.RecordCapture(input)
	if err != nil {
		t.Fatalf("RecordCapture rev 2: %v", err)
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

func TestAutopilotWorkspaceResolutionSyncAndConflicts(t *testing.T) {
	st, _ := newTestStore(t)

	// Two ambiguous conversations mentioning "payments"
	_, err := st.RecordCapture(models.CaptureInput{
		ConversationID: "conv_pay_1",
		Title:          "Payments API v1",
		Workspace:      "payments",
		Coverage:       models.CoverageComplete,
		LoadedCount:    1,
		AdapterVersion: "gemini-dom-2.0",
		Messages: []models.CapturedMessage{
			{ID: "p1", Ordinal: 1, Role: "user", Text: "We will use PostgreSQL for the payments ledger."},
		},
	})
	if err != nil {
		t.Fatalf("RecordCapture pay1: %v", err)
	}
	_, err = st.RecordCapture(models.CaptureInput{
		ConversationID: "conv_pay_2",
		Title:          "Payments API v2",
		Workspace:      "payments",
		Coverage:       models.CoverageComplete,
		LoadedCount:    1,
		AdapterVersion: "gemini-dom-2.0",
		Messages: []models.CapturedMessage{
			{ID: "p2", Ordinal: 1, Role: "user", Text: "We will use SQLite for the payments cache."},
		},
	})
	if err != nil {
		t.Fatalf("RecordCapture pay2: %v", err)
	}

	// Ambiguous workspace must NOT auto-bind or leak context
	resAmb, err := st.ResolveWorkspace("/home/dev/payments", "", "")
	if err != nil {
		t.Fatalf("ResolveWorkspace ambiguous: %v", err)
	}
	if resAmb.Status != "ambiguous" {
		t.Fatalf("expected ambiguous status, got %s", resAmb.Status)
	}

	// Unique high-confidence workspace auto-binds
	hUnique, err := st.RecordCapture(models.CaptureInput{
		ConversationID: "conv_orch",
		Title:          "orchestrator-core",
		Workspace:      "orchestrator-core",
		Coverage:       models.CoverageComplete,
		LoadedCount:    2,
		AdapterVersion: "gemini-dom-2.0",
		Messages: []models.CapturedMessage{
			{ID: "o1", Ordinal: 1, Role: "user", Text: "We will use PostgreSQL for orchestrator-core state."},
			{ID: "o2", Ordinal: 2, Role: "user", Text: "We will use SQLite for orchestrator-core state."},
		},
	})
	if err != nil {
		t.Fatalf("RecordCapture unique: %v", err)
	}
	if len(hUnique.Conflicts) == 0 {
		t.Fatalf("expected direct contradiction between PostgreSQL and SQLite to be preserved as conflict")
	}

	resBound, err := st.ResolveWorkspace("/home/dev/orchestrator-core", "", "")
	if err != nil {
		t.Fatalf("ResolveWorkspace bound: %v", err)
	}
	if resBound.Status != "bound" || resBound.HandoffID != hUnique.ID {
		t.Fatalf("expected bound to %s, got %+v", hUnique.ID, resBound)
	}

	// SyncContext with database task surfaces conflict
	syncConflict, err := st.SyncContext("/home/dev/orchestrator-core", "", "", 0, "Configure database schema", 1200)
	if err != nil {
		t.Fatalf("SyncContext conflict: %v", err)
	}
	if syncConflict.Status != "conflict" {
		t.Fatalf("expected conflict status for database task, got %s", syncConflict.Status)
	}

	// SyncContext with unrelated task returns snapshot, then unchanged when known_revision == head
	syncSnap, err := st.SyncContext("/home/dev/orchestrator-core", "", "", 0, "Fix typo in README", 1200)
	if err != nil {
		t.Fatalf("SyncContext snapshot: %v", err)
	}
	if syncSnap.Status != "snapshot" || syncSnap.Revision != 1 {
		t.Fatalf("expected snapshot rev 1, got status=%s rev=%d", syncSnap.Status, syncSnap.Revision)
	}

	syncUnchanged, err := st.SyncContext("/home/dev/orchestrator-core", "", "", 1, "Fix typo in README", 1200)
	if err != nil {
		t.Fatalf("SyncContext unchanged: %v", err)
	}
	if syncUnchanged.Status != "unchanged" {
		t.Fatalf("expected unchanged, got %s", syncUnchanged.Status)
	}

	// Acknowledge and report progress -> GetReturnContext must return formatted Antigravity brief
	if _, err := st.AcknowledgeRevision(hUnique.ID, 1, "ag-test"); err != nil {
		t.Fatalf("AcknowledgeRevision: %v", err)
	}
	if err := st.ReportProgress(models.ProgressReport{
		HandoffID:   hUnique.ID,
		Revision:    1,
		State:       "completed",
		Summary:     "Configured orchestrator-core DB.",
		Implemented: []string{"Added SQLite WAL"},
		TestsRun:    []string{"go test ./..."},
	}); err != nil {
		t.Fatalf("ReportProgress: %v", err)
	}
	retCtx, err := st.GetReturnContext("conv_orch")
	if err != nil {
		t.Fatalf("GetReturnContext: %v", err)
	}
	if !retCtx.HasUpdate || !strings.Contains(retCtx.BriefMarkdown, "Configured orchestrator-core DB.") {
		t.Fatalf("unexpected ReturnContext: %+v", retCtx)
	}
}
