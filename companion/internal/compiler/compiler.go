package compiler

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/relay/companion/internal/crypto"
	"github.com/relay/companion/internal/models"
)

var (
	codeFenceRe     = regexp.MustCompile("(?s)```([a-zA-Z0-9_+-]*)[ \\t]*\\n(.*?)```")
	rejectedRe      = regexp.MustCompile(`(?i)\b(reject(?:ed)?|do not use|don't use|instead of|ruled out|avoid|drop(?:ped)?|not using|switch(?:ed)? from)\b`)
	decisionRe      = regexp.MustCompile(`(?i)\b(decided|confirmed|we will use|will use|use |chosen|agreed|let's go with|active scope|keep the|prefer)\b`)
	constraintRe    = regexp.MustCompile(`(?i)\b(must not|must |constraint|require(?:d|s)|only |never |limit|python \d|node \d|go \d|single-node|no cloud)\b`)
	acceptRe        = regexp.MustCompile(`(?i)\b(acceptance|test(?:s)? pass|verify|definition of done|must resume|without duplicating|audit reports)\b`)
	questionRe      = regexp.MustCompile(`\?$`)
	userAcceptAckRe = regexp.MustCompile(`(?i)\b(sounds good|approved|let's do that|yes,? use|go ahead|i agree|confirmed|works for me|accept that)\b`)
	supersedeRe     = regexp.MustCompile(`(?i)\b(instead of|switch(?:ed)? from|replace .+ with|rather than)\b`)
)

// techCategories groups mutually exclusive choices in common domains for contradiction detection.
var techCategories = map[string][]string{
	"database":  {"postgresql", "postgres", "sqlite", "mysql", "mariadb", "mongodb", "dynamodb"},
	"frontend":  {"react", "vue", "svelte", "angular", "solidjs"},
	"backend":   {"golang", "python", "node.js", "nodejs", "rust", "java"},
	"transport": {"native messaging", "websocket", "http polling", "grpc"},
	"auth":      {"jwt", "oauth2", "session cookies", "auth0", "clerk"},
}

// ComputeContentDigest returns a deterministic hash of all captured messages and artifacts.
func ComputeContentDigest(messages []models.CapturedMessage, artifacts []models.Artifact) string {
	var b strings.Builder
	for _, m := range messages {
		fp := m.Fingerprint
		if fp == "" {
			fp = crypto.SHA256Hex(fmt.Sprintf("%s:%d:%s", m.Role, m.Ordinal, m.Text))
		}
		b.WriteString(fmt.Sprintf("m:%d:%s:%s;", m.Ordinal, m.Role, fp))
	}
	for _, a := range artifacts {
		h := a.Hash
		if h == "" {
			h = crypto.SHA256Hex(a.Content)
		}
		b.WriteString(fmt.Sprintf("a:%s;", h))
	}
	return crypto.SHA256Hex(b.String())
}

// CompileCapture deterministically compiles captured Gemini turns into structured state.
// Assistant proposals are kept as "assistant_proposal" (state: "proposed") and never
// promoted to binding active decisions/constraints without explicit user evidence.
func CompileCapture(existing *models.Handoff, input models.CaptureInput, targetRevision int) (*models.Handoff, []models.Artifact) {
	now := time.Now().UTC().Format(time.RFC3339)

	h := &models.Handoff{
		ID:             fmt.Sprintf("h_%s", shortHash(input.ConversationID)),
		ConversationID: input.ConversationID,
		Title:          fallbackTitle(input.Title, input.ConversationID),
		Workspace:      strings.TrimSpace(input.Workspace),
		Status:         models.StatusActive,
		Revision:       targetRevision,
		Build:          fmt.Sprintf("Head · Rev %d", targetRevision),
		Updated:        "Just now",
		UpdatedAt:      now,
		Loaded:         input.LoadedCount,
		CoverageStatus: input.Coverage,
		CoverageDesc:   input.CoverageReason,
	}
	if input.EstimatedTotal != nil {
		h.Estimated = fmt.Sprintf("~%d", *input.EstimatedTotal)
	} else {
		h.Estimated = "Unknown"
	}
	h.Coverage = coverageLabel(input.Coverage)

	existingByID := map[string]models.CompiledItem{}
	if existing != nil {
		h.ID = existing.ID
		if strings.TrimSpace(input.Title) == "" || input.Title == "Gemini Conversation" {
			h.Title = existing.Title
		}
		if h.Workspace == "" && existing.Workspace != "" {
			h.Workspace = existing.Workspace
		}
		h.AckedRevision = existing.AckedRevision
		h.Goal = existing.Goal
		for _, it := range existing.Items {
			existingByID[it.ID] = it
		}
	}

	var artifacts []models.Artifact
	seenArtifacts := map[string]bool{}
	for _, a := range input.Artifacts {
		if a.Hash == "" {
			a.Hash = crypto.SHA256Hex(a.Content)
		}
		if a.ID == "" {
			a.ID = "art_" + a.Hash[:12]
		}
		a.HandoffID = h.ID
		if a.CapturedAt == "" {
			a.CapturedAt = now
		}
		if !seenArtifacts[a.Hash] {
			seenArtifacts[a.Hash] = true
			artifacts = append(artifacts, a)
		}
	}

	var items []models.CompiledItem
	var proposedItems []models.CompiledItem
	var inferredGoal string

	decisions := []string{}
	constraints := []string{}
	questions := []string{}
	acceptance := []string{}
	rejected := []string{}

	var lastAssistantProposals []int // indices in items

	for _, msg := range input.Messages {
		matches := codeFenceRe.FindAllStringSubmatch(msg.Text, -1)
		for idx, m := range matches {
			lang := strings.TrimSpace(m[1])
			code := m[2]
			if strings.TrimSpace(code) == "" {
				continue
			}
			hash := crypto.SHA256Hex(code)
			if !seenArtifacts[hash] {
				seenArtifacts[hash] = true
				name := fmt.Sprintf("snippet_%d_%d.%s", msg.Ordinal, idx+1, extForLang(lang))
				artifacts = append(artifacts, models.Artifact{
					ID:          "art_" + hash[:12],
					HandoffID:   h.ID,
					Name:        name,
					Language:    langLabel(lang),
					MediaType:   "text/plain",
					Hash:        hash,
					Content:     code,
					SourceMsgID: msg.ID,
					CapturedAt:  now,
				})
			}
		}

		isUser := strings.EqualFold(msg.Role, "user")
		cleanText := codeFenceRe.ReplaceAllString(msg.Text, "")

		// If user explicitly accepts prior assistant proposals, promote those proposals.
		if isUser && userAcceptAckRe.MatchString(cleanText) && len(lastAssistantProposals) > 0 {
			for _, idx := range lastAssistantProposals {
				items[idx].Authority = models.AuthorityUserAccepted
				items[idx].State = "active"
				items[idx].Confidence = 0.85
				items[idx].UpdatedRevision = targetRevision
				items[idx].Sources = append(items[idx].Sources, models.SourceRef{
					MessageID: msg.ID,
					Ordinal:   msg.Ordinal,
					Role:      msg.Role,
					Excerpt:   truncateExcerpt(cleanText),
				})
				switch items[idx].Kind {
				case "decision":
					decisions = appendUnique(decisions, items[idx].Text)
				case "constraint":
					constraints = appendUnique(constraints, items[idx].Text)
				case "acceptance":
					acceptance = appendUnique(acceptance, items[idx].Text)
				}
			}
			lastAssistantProposals = nil
		}

		if !isUser {
			lastAssistantProposals = nil
		}

		sentences := splitSentences(cleanText)
		for _, s := range sentences {
			s = strings.TrimSpace(s)
			if len(s) < 12 || len(s) > 320 {
				continue
			}
			ref := models.SourceRef{
				MessageID: msg.ID,
				Ordinal:   msg.Ordinal,
				Role:      msg.Role,
				Excerpt:   s,
			}

			if inferredGoal == "" && isUser && len(s) >= 20 {
				inferredGoal = s
			}

			var kind, state string
			switch {
			case rejectedRe.MatchString(s):
				kind, state = "rejected", "rejected"
			case acceptRe.MatchString(s):
				kind, state = "acceptance", "active"
			case constraintRe.MatchString(s):
				kind, state = "constraint", "active"
			case questionRe.MatchString(s):
				kind, state = "question", "active"
			case decisionRe.MatchString(s):
				kind, state = "decision", "active"
			default:
				continue
			}

			authority := models.AuthorityUserExplicit
			confidence := 0.95
			if !isUser {
				authority = models.AuthorityAssistantProposal
				confidence = 0.65
				if state == "active" {
					state = "proposed"
				}
			} else if kind == "question" {
				confidence = 0.90
			}

			id := "itm_" + shortHash(kind+":"+s)
			createdRev := targetRevision
			if prev, ok := existingByID[id]; ok && prev.CreatedRevision > 0 {
				createdRev = prev.CreatedRevision
			}

			item := models.CompiledItem{
				ID:              id,
				Kind:            kind,
				Text:            s,
				Authority:       authority,
				Confidence:      confidence,
				State:           state,
				Origin:          authority,
				Topic:           detectTopic(s),
				CreatedRevision: createdRev,
				UpdatedRevision: targetRevision,
				Sources:         []models.SourceRef{ref},
			}
			items = append(items, item)

			if !isUser {
				if kind == "decision" || kind == "constraint" || kind == "acceptance" {
					lastAssistantProposals = append(lastAssistantProposals, len(items)-1)
				}
				continue
			}

			switch kind {
			case "rejected":
				rejected = appendUnique(rejected, s)
			case "acceptance":
				acceptance = appendUnique(acceptance, s)
			case "constraint":
				constraints = appendUnique(constraints, s)
			case "question":
				questions = appendUnique(questions, s)
			case "decision":
				decisions = appendUnique(decisions, s)
			}
		}
	}

	// Collect remaining unaccepted assistant proposals separately.
	for _, it := range items {
		if it.Authority == models.AuthorityAssistantProposal && it.State == "proposed" {
			proposedItems = append(proposedItems, it)
		}
	}

	// Detect explicit supersession and direct contradictions among binding items.
	conflicts := detectConflictsAndSupersession(&items, &decisions, &constraints, targetRevision)

	if h.Goal == "" {
		h.Goal = inferredGoal
	}
	if existing != nil {
		h.ProposedDelta = computeDelta(existing, decisions, constraints, questions, artifacts, conflicts)
	}
	h.Decisions = decisions
	h.Constraints = constraints
	h.Questions = questions
	h.Acceptance = acceptance
	h.Rejected = rejected
	h.Items = items
	h.ProposedItems = proposedItems
	h.Conflicts = conflicts
	h.Artifacts = artifacts
	h.ContentDigest = ComputeContentDigest(input.Messages, artifacts)

	return h, artifacts
}

func detectTopic(text string) string {
	lower := strings.ToLower(text)
	for cat, terms := range techCategories {
		for _, t := range terms {
			if strings.Contains(lower, t) {
				return cat + ":" + t
			}
		}
	}
	return ""
}

func detectConflictsAndSupersession(items *[]models.CompiledItem, decisions, constraints *[]string, rev int) []models.ConflictItem {
	var conflicts []models.ConflictItem
	seenConflict := map[string]bool{}

	// First pass: handle explicit supersession ("instead of X", "switch from X to Y")
	for i := range *items {
		it := &(*items)[i]
		if it.State != "active" && it.State != "rejected" {
			continue
		}
		if it.Authority != models.AuthorityUserExplicit && it.Authority != models.AuthorityUserAccepted {
			continue
		}
		if !supersedeRe.MatchString(it.Text) {
			continue
		}
		// Mark earlier active items in the same category (or sharing a specific tech term) as superseded.
		cat := strings.SplitN(it.Topic, ":", 2)[0]
		if cat == "" {
			continue
		}
		for j := 0; j < i; j++ {
			prev := &(*items)[j]
			if prev.State == "active" && strings.HasPrefix(prev.Topic, cat+":") && prev.Topic != it.Topic {
				prev.State = "superseded"
				prev.SupersededBy = it.ID
				prev.UpdatedRevision = rev
				*decisions = removeStr(*decisions, prev.Text)
				*constraints = removeStr(*constraints, prev.Text)
			}
		}
	}

	// Second pass: detect unresolved direct contradictions among active/rejected binding items.
	for i := 0; i < len(*items); i++ {
		a := &(*items)[i]
		if a.Authority != models.AuthorityUserExplicit && a.Authority != models.AuthorityUserAccepted {
			continue
		}
		if a.State != "active" && a.State != "rejected" {
			continue
		}
		if a.Topic == "" {
			continue
		}
		catA, termA := splitTopic(a.Topic)

		for j := i + 1; j < len(*items); j++ {
			b := &(*items)[j]
			if b.Authority != models.AuthorityUserExplicit && b.Authority != models.AuthorityUserAccepted {
				continue
			}
			if b.State != "active" && b.State != "rejected" {
				continue
			}
			if b.Topic == "" {
				continue
			}
			catB, termB := splitTopic(b.Topic)
			if catA != catB {
				continue
			}

			// Case 1: Active decision/constraint for termA vs explicit rejection of termA
			sameTermNegated := termA == termB && ((a.State == "active" && b.State == "rejected") || (a.State == "rejected" && b.State == "active"))
			// Case 2: Two active items choosing different mutually exclusive terms in the same category without supersession
			mutuallyExclusiveActive := termA != termB && a.State == "active" && b.State == "active" && !supersedeRe.MatchString(b.Text)

			if sameTermNegated || mutuallyExclusiveActive {
				cid := "cnf_" + shortHash(catA+":"+a.ID+":"+b.ID)
				if seenConflict[cid] {
					continue
				}
				seenConflict[cid] = true
				conflicts = append(conflicts, models.ConflictItem{
					ID:               cid,
					Topic:            catA,
					Description:      fmt.Sprintf("Conflicting %s directives: %q vs %q", catA, a.Text, b.Text),
					Items:            []models.CompiledItem{*a, *b},
					DetectedRevision: rev,
				})
			}
		}
	}

	return conflicts
}

func splitTopic(topic string) (string, string) {
	parts := strings.SplitN(topic, ":", 2)
	if len(parts) != 2 {
		return topic, ""
	}
	// Normalize postgres/postgresql, nodejs/node.js
	t := parts[1]
	switch t {
	case "postgres":
		t = "postgresql"
	case "nodejs":
		t = "node.js"
	}
	return parts[0], t
}

func removeStr(list []string, target string) []string {
	var out []string
	for _, s := range list {
		if s != target {
			out = append(out, s)
		}
	}
	return out
}

func computeDelta(existing *models.Handoff, newDec, newCon, newQ []string, newArts []models.Artifact, conflicts []models.ConflictItem) *models.RevisionDelta {
	delta := &models.RevisionDelta{FromRevision: existing.Revision}
	oldDec := toSet(existing.Decisions)
	for _, d := range newDec {
		if !oldDec[d] {
			delta.Added = append(delta.Added, "Decision: "+d)
		}
	}
	newDecSet := toSet(newDec)
	for _, d := range existing.Decisions {
		if !newDecSet[d] {
			delta.Superseded = append(delta.Superseded, "Decision: "+d)
		}
	}
	oldCon := toSet(existing.Constraints)
	for _, c := range newCon {
		if !oldCon[c] {
			delta.Added = append(delta.Added, "Constraint: "+c)
		}
	}
	oldQ := toSet(existing.Questions)
	for _, q := range newQ {
		if !oldQ[q] {
			delta.NewQuestions = append(delta.NewQuestions, q)
		}
	}
	oldArt := map[string]bool{}
	for _, a := range existing.Artifacts {
		oldArt[a.Hash] = true
	}
	for _, a := range newArts {
		if !oldArt[a.Hash] {
			delta.NewArtifacts = append(delta.NewArtifacts, a.Name)
		}
	}
	if len(delta.Added) == 0 && len(delta.Superseded) == 0 && len(delta.NewQuestions) == 0 && len(delta.NewArtifacts) == 0 && len(conflicts) == 0 {
		return nil
	}
	return delta
}

func splitSentences(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	var out []string
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimLeft(line, "-*•0123456789.) "))
		if line == "" {
			continue
		}
		parts := strings.Split(line, ". ")
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func truncateExcerpt(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 120 {
		return s
	}
	return s[:117] + "..."
}

func shortHash(s string) string {
	return crypto.SHA256Hex(s)[:12]
}

func fallbackTitle(title, convID string) string {
	t := strings.TrimSpace(title)
	if t != "" {
		return t
	}
	if len(convID) > 12 {
		return "Gemini-" + convID[:12]
	}
	return "Gemini-Handoff"
}

func coverageLabel(c models.CoverageStatus) string {
	switch c {
	case models.CoverageComplete:
		return "Complete capture"
	case models.CoveragePartial:
		return "Partial capture"
	case models.CoverageFailed:
		return "Capture failed"
	default:
		return "Coverage unknown"
	}
}

func extForLang(lang string) string {
	switch strings.ToLower(lang) {
	case "python", "py":
		return "py"
	case "sql":
		return "sql"
	case "json":
		return "json"
	case "typescript", "ts":
		return "ts"
	case "javascript", "js":
		return "js"
	case "go", "golang":
		return "go"
	case "rust", "rs":
		return "rs"
	case "bash", "sh":
		return "sh"
	default:
		return "txt"
	}
}

func langLabel(lang string) string {
	if lang == "" {
		return "Text"
	}
	return strings.ToUpper(lang[:1]) + lang[1:]
}

func appendUnique(list []string, val string) []string {
	for _, item := range list {
		if item == val {
			return list
		}
	}
	return append(list, val)
}

func toSet(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, s := range list {
		m[s] = true
	}
	return m
}
