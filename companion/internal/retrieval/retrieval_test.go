package retrieval_test

import (
	"testing"

	"github.com/relay/companion/internal/models"
	"github.com/relay/companion/internal/retrieval"
)

func TestSearchAndBudgetedPacket(t *testing.T) {
	msgs := []models.SourceMsg{
		{ID: "m1", Ordinal: 1, Role: "user", Text: "We need SQLite WAL mode with busy_timeout=5000."},
		{ID: "m2", Ordinal: 2, Role: "assistant", Text: "Use modernc.org/sqlite for pure Go builds."},
		{ID: "m3", Ordinal: 3, Role: "user", Text: "Error SQLITE_BUSY occurred during concurrent writes."},
	}

	res := retrieval.SearchMessages(msgs, "SQLITE_BUSY", "", 5)
	if len(res) == 0 || res[0].MessageID != "m3" {
		t.Fatalf("expected m3 as top match for SQLITE_BUSY, got %+v", res)
	}

	h := models.Handoff{
		ID:             "h_test",
		Title:          "Test",
		Workspace:      "test-ws",
		Revision:       1,
		Goal:           "Ship Relay",
		Constraints:    []string{"Must run offline", "No wildcard CORS"},
		Acceptance:     []string{"All tests pass"},
		Decisions:      []string{"Use Go 1.27", "Use SQLite WAL", "Exclude cloud sync", "Enforce 1200 token budget"},
		Rejected:       []string{"MongoDB"},
		CoverageStatus: models.CoveragePartial,
		Coverage:       "Partial capture",
		CoverageDesc:   "Loaded messages only",
	}

	pkt := retrieval.BuildContextPacket(h, "SQLite WAL", 80)
	if !pkt.Truncated || len(pkt.Omitted) == 0 {
		t.Fatalf("expected tight token budget (80) to truncate and report omissions, got %+v", pkt)
	}
	if pkt.EstimatedTokens > pkt.TokenBudget {
		t.Fatalf("estimated tokens %d exceeded budget %d", pkt.EstimatedTokens, pkt.TokenBudget)
	}
	if pkt.CoverageWarning == "" {
		t.Fatalf("expected coverage warning for partial capture")
	}
}
