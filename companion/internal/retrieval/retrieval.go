package retrieval

import (
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/relay/companion/internal/models"
)

var tokenRe = regexp.MustCompile(`[a-zA-Z0-9_./:-]+`)

type SearchResult struct {
	MessageID string  `json:"message_id"`
	Ordinal   int     `json:"ordinal"`
	Role      string  `json:"role"`
	Text      string  `json:"text"`
	Score     float64 `json:"score"`
}

// EstimateTokens provides a deterministic character-based token estimate (~4 chars/token)
// clearly labeled as "estimated_chars_div_4" in ContextPacket.Tokenizer.
func EstimateTokens(text string) int {
	if len(text) == 0 {
		return 0
	}
	return (len(text) + 3) / 4
}

// SearchMessages performs deterministic BM25 lexical retrieval over decrypted messages.
func SearchMessages(messages []models.SourceMsg, query string, roleFilter string, limit int) []SearchResult {
	if limit <= 0 {
		limit = 10
	}
	query = strings.TrimSpace(query)
	var filtered []models.SourceMsg
	for _, m := range messages {
		if roleFilter != "" && !strings.EqualFold(m.Role, roleFilter) {
			continue
		}
		filtered = append(filtered, m)
	}

	if query == "" {
		var results []SearchResult
		for i, m := range filtered {
			if i >= limit {
				break
			}
			results = append(results, SearchResult{
				MessageID: m.ID,
				Ordinal:   m.Ordinal,
				Role:      m.Role,
				Text:      m.Text,
				Score:     1.0,
			})
		}
		return results
	}

	qTerms := tokenize(query)
	if len(qTerms) == 0 {
		return nil
	}

	N := float64(len(filtered))
	if N == 0 {
		return nil
	}

	docTerms := make([][]string, len(filtered))
	df := make(map[string]int)
	totalLen := 0
	for i, m := range filtered {
		terms := tokenize(m.Text)
		docTerms[i] = terms
		totalLen += len(terms)
		seen := make(map[string]bool)
		for _, t := range terms {
			if !seen[t] {
				seen[t] = true
				df[t]++
			}
		}
	}
	avgDL := float64(totalLen) / N
	if avgDL == 0 {
		avgDL = 1
	}

	const k1 = 1.5
	const b = 0.75
	lowerQuery := strings.ToLower(query)

	var results []SearchResult
	for i, m := range filtered {
		tf := make(map[string]int)
		for _, t := range docTerms[i] {
			tf[t]++
		}
		dl := float64(len(docTerms[i]))
		score := 0.0
		for _, qt := range qTerms {
			f := float64(tf[qt])
			if f == 0 {
				continue
			}
			idf := math.Log(1 + (N-float64(df[qt])+0.5)/(float64(df[qt])+0.5))
			score += idf * ((f * (k1 + 1)) / (f + k1*(1-b+b*(dl/avgDL))))
		}
		// Exact substring boost for technical terms, endpoints, error text
		if strings.Contains(strings.ToLower(m.Text), lowerQuery) {
			score += 2.5
		}
		if score > 0 {
			results = append(results, SearchResult{
				MessageID: m.ID,
				Ordinal:   m.Ordinal,
				Role:      m.Role,
				Text:      m.Text,
				Score:     score,
			})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			return results[i].Ordinal < results[j].Ordinal
		}
		return results[i].Score > results[j].Score
	})

	if len(results) > limit {
		results = results[:limit]
	}
	return results
}

// BuildContextPacket constructs a task-conditioned, budget-enforced context packet
// that excludes rejected/superseded items and tracks omissions honestly.
func BuildContextPacket(h models.Handoff, task string, tokenBudget int) models.ContextPacket {
	if tokenBudget <= 0 {
		tokenBudget = 1200
	}

	pkt := models.ContextPacket{
		HandoffID:      h.ID,
		Title:          h.Title,
		Workspace:      h.Workspace,
		Revision:       h.Revision,
		Goal:           h.Goal,
		CurrentPhase:   h.Build,
		CoverageStatus: h.CoverageStatus,
		TokenBudget:    tokenBudget,
		Tokenizer:      "estimated_chars_div_4",
		AvailableDetails: []string{
			"relay_search_evidence: search original captured messages",
			"relay_get_artifact: retrieve exact artifact content by id or hash",
			"relay_get_source_passages: retrieve source passages for compiled state",
		},
	}

	if h.CoverageStatus != models.CoverageComplete {
		pkt.CoverageWarning = h.Coverage + ": " + h.CoverageDesc
	}

	used := EstimateTokens(pkt.Title) + EstimateTokens(pkt.Goal) + EstimateTokens(pkt.CoverageWarning) + 40

	// Reserve budget for hard constraints and acceptance criteria first
	for _, c := range h.Constraints {
		cost := EstimateTokens(c) + 4
		if used+cost <= tokenBudget {
			pkt.HardConstraints = append(pkt.HardConstraints, models.CompiledItem{
				Kind: "constraint", Text: c, State: "active",
			})
			used += cost
		} else {
			pkt.Truncated = true
			pkt.Omitted = append(pkt.Omitted, "constraint: "+truncateLabel(c))
		}
	}

	for _, a := range h.Acceptance {
		cost := EstimateTokens(a) + 4
		if used+cost <= tokenBudget {
			pkt.Acceptance = append(pkt.Acceptance, models.CompiledItem{
				Kind: "acceptance", Text: a, State: "active",
			})
			used += cost
		} else {
			pkt.Truncated = true
			pkt.Omitted = append(pkt.Omitted, "acceptance: "+truncateLabel(a))
		}
	}

	// Score decisions against task if provided
	taskTerms := tokenize(task)
	type scoredStr struct {
		text  string
		score int
	}
	var decs []scoredStr
	for _, d := range h.Decisions {
		s := 0
		ld := strings.ToLower(d)
		for _, t := range taskTerms {
			if strings.Contains(ld, t) {
				s++
			}
		}
		decs = append(decs, scoredStr{text: d, score: s})
	}
	sort.SliceStable(decs, func(i, j int) bool { return decs[i].score > decs[j].score })

	for _, d := range decs {
		cost := EstimateTokens(d.text) + 4
		if used+cost <= tokenBudget {
			pkt.ActiveDecisions = append(pkt.ActiveDecisions, models.CompiledItem{
				Kind: "decision", Text: d.text, State: "active",
			})
			used += cost
		} else {
			pkt.Truncated = true
			pkt.Omitted = append(pkt.Omitted, "decision: "+truncateLabel(d.text))
		}
	}

	for _, q := range h.Questions {
		cost := EstimateTokens(q) + 4
		if used+cost <= tokenBudget {
			pkt.OpenQuestions = append(pkt.OpenQuestions, models.CompiledItem{
				Kind: "question", Text: q, State: "active",
			})
			used += cost
		} else {
			pkt.Truncated = true
			pkt.Omitted = append(pkt.Omitted, "question: "+truncateLabel(q))
		}
	}

	// Include artifact metadata references (never inline large bodies)
	for _, art := range h.Artifacts {
		ref := models.Artifact{
			ID:        art.ID,
			Name:      art.Name,
			Language:  art.Language,
			MediaType: art.MediaType,
			Hash:      art.Hash,
		}
		cost := EstimateTokens(art.Name) + 12
		if used+cost <= tokenBudget {
			pkt.Artifacts = append(pkt.Artifacts, ref)
			used += cost
		} else {
			pkt.Truncated = true
			pkt.Omitted = append(pkt.Omitted, "artifact: "+art.Name)
		}
	}

	pkt.EstimatedTokens = used
	return pkt
}

func tokenize(s string) []string {
	raw := tokenRe.FindAllString(strings.ToLower(s), -1)
	return raw
}

func truncateLabel(s string) string {
	if len(s) <= 48 {
		return s
	}
	return s[:45] + "..."
}
