package compiler_test

import (
	"testing"

	"github.com/relay/companion/internal/compiler"
	"github.com/relay/companion/internal/models"
)

func TestAssistantProposalsNotPromotedWithoutUserAcceptance(t *testing.T) {
	input := models.CaptureInput{
		ConversationID: "conv_auth",
		Title:          "Auth Test",
		Coverage:       models.CoverageComplete,
		LoadedCount:    2,
		Messages: []models.CapturedMessage{
			{ID: "m1", Ordinal: 1, Role: "user", Text: "We need caching for the API."},
			{ID: "m2", Ordinal: 2, Role: "assistant", Text: "We will use Redis for caching and we must require TLS."},
		},
	}

	h, _ := compiler.CompileCapture(nil, input, 1)
	if len(h.Decisions) != 0 || len(h.Constraints) != 0 {
		t.Fatalf("assistant proposals leaked into binding decisions/constraints: dec=%v con=%v", h.Decisions, h.Constraints)
	}
	if len(h.ProposedItems) == 0 {
		t.Fatalf("expected assistant proposals to be recorded in ProposedItems")
	}
	for _, p := range h.ProposedItems {
		if p.Authority != models.AuthorityAssistantProposal || p.State != "proposed" {
			t.Fatalf("unexpected proposal authority/state: %+v", p)
		}
	}
}

func TestUserAcceptancePromotesProposal(t *testing.T) {
	input := models.CaptureInput{
		ConversationID: "conv_acc",
		Title:          "Accept Test",
		Coverage:       models.CoverageComplete,
		LoadedCount:    3,
		Messages: []models.CapturedMessage{
			{ID: "m1", Ordinal: 1, Role: "user", Text: "What database should we pick?"},
			{ID: "m2", Ordinal: 2, Role: "assistant", Text: "We will use PostgreSQL for metadata."},
			{ID: "m3", Ordinal: 3, Role: "user", Text: "Sounds good, approved."},
		},
	}

	h, _ := compiler.CompileCapture(nil, input, 1)
	if len(h.Decisions) != 1 {
		t.Fatalf("expected 1 accepted decision, got %v", h.Decisions)
	}
}

func TestContradictionPreservedWithoutLastWriteWins(t *testing.T) {
	input := models.CaptureInput{
		ConversationID: "conv_conflict",
		Title:          "Conflict Test",
		Coverage:       models.CoverageComplete,
		LoadedCount:    2,
		Messages: []models.CapturedMessage{
			{ID: "m1", Ordinal: 1, Role: "user", Text: "We will use PostgreSQL for storage."},
			{ID: "m2", Ordinal: 2, Role: "user", Text: "We will use SQLite for storage."},
		},
	}

	h, _ := compiler.CompileCapture(nil, input, 1)
	if len(h.Conflicts) == 0 {
		t.Fatalf("expected contradiction between PostgreSQL and SQLite to be preserved")
	}
	if len(h.Decisions) != 2 {
		t.Fatalf("expected both conflicting decisions preserved, got %v", h.Decisions)
	}
}

func TestExplicitSupersessionResolvesEarlierDecision(t *testing.T) {
	input := models.CaptureInput{
		ConversationID: "conv_sup",
		Title:          "Supersede Test",
		Coverage:       models.CoverageComplete,
		LoadedCount:    2,
		Messages: []models.CapturedMessage{
			{ID: "m1", Ordinal: 1, Role: "user", Text: "We will use PostgreSQL for storage."},
			{ID: "m2", Ordinal: 2, Role: "user", Text: "Let's switch from PostgreSQL and use SQLite instead of PostgreSQL."},
		},
	}

	h, _ := compiler.CompileCapture(nil, input, 1)
	if len(h.Conflicts) != 0 {
		t.Fatalf("expected explicit supersession to avoid conflict, got %+v", h.Conflicts)
	}
}
