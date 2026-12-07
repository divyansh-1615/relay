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
	codeFenceRe = regexp.MustCompile("(?s)```([a-zA-Z0-9_+-]*)[ \\t]*\\n(.*?)```")
	rejectedRe  = regexp.MustCompile(`(?i)\b(reject(?:ed)?|do not use|don't use|instead of|ruled out|avoid|drop(?:ped)?|not using|switch(?:ed)? from)\b`)
	decisionRe  = regexp.MustCompile(`(?i)\b(decided|confirmed|we will use|use |chosen|agreed|let's go with|active scope|keep the)\b`)
	constraintRe = regexp.MustCompile(`(?i)\b(must not|must |constraint|require(?:d|s)|only |never |limit|python \d|node \d|go \d|single-node|no cloud)\b`)
	acceptRe    = regexp.MustCompile(`(?i)\b(acceptance|test(?:s)? pass|verify|definition of done|must resume|without duplicating|audit reports)\b`)
	questionRe  = regexp.MustCompile(`\?$`)
)

func CompileCapture(existing *models.Handoff, input models.CaptureInput) (*models.Handoff, []models.Artifact) {
	now := time.Now().UTC().Format(time.RFC3339)

	h := &models.Handoff{
		ID:             fmt.Sprintf("h_%s", shortHash(input.ConversationID)),
		ConversationID: input.ConversationID,
		Title:          fallbackTitle(input.Title, input.ConversationID),
		Workspace:      fallbackWorkspace(input.Workspace, input.Title),
		Status:         models.StatusReview,
		Revision:       0,
		Build:          "Not picked up",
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

	if existing != nil {
		h.ID = existing.ID
		h.Title = existing.Title
		if existing.Workspace != "" {
			h.Workspace = existing.Workspace
		}
		h.Status = existing.Status
		h.Revision = existing.Revision
		h.AckedRevision = existing.AckedRevision
		h.Build = existing.Build
		h.Goal = existing.Goal
	}

	var items []models.CompiledItem
	var artifacts = []models.Artifact{}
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

	var inferredGoal string
	decisions := []string{}
	constraints := []string{}
	questions := []string{}
	acceptance := []string{}
	rejected := []string{}

	for _, msg := range input.Messages {
		// Extract fenced code blocks if not already extracted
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

		cleanText := codeFenceRe.ReplaceAllString(msg.Text, "")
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

			if inferredGoal == "" && msg.Role == "user" && len(s) >= 20 {
				inferredGoal = s
			}

			switch {
			case rejectedRe.MatchString(s):
				rejected = appendUnique(rejected, s)
				items = append(items, models.CompiledItem{
					ID:      "itm_" + shortHash("rej:"+s),
					Kind:    "rejected",
					Text:    s,
					State:   "rejected",
					Origin:  "inferred",
					Sources: []models.SourceRef{ref},
				})
			case acceptRe.MatchString(s):
				acceptance = appendUnique(acceptance, s)
				items = append(items, models.CompiledItem{
					ID:      "itm_" + shortHash("acc:"+s),
					Kind:    "acceptance",
					Text:    s,
					State:   "active",
					Origin:  "inferred",
					Sources: []models.SourceRef{ref},
				})
			case constraintRe.MatchString(s):
				constraints = appendUnique(constraints, s)
				items = append(items, models.CompiledItem{
					ID:      "itm_" + shortHash("con:"+s),
					Kind:    "constraint",
					Text:    s,
					State:   "active",
					Origin:  "inferred",
					Sources: []models.SourceRef{ref},
				})
			case questionRe.MatchString(s):
				questions = appendUnique(questions, s)
				items = append(items, models.CompiledItem{
					ID:      "itm_" + shortHash("q:"+s),
					Kind:    "question",
					Text:    s,
					State:   "active",
					Origin:  "inferred",
					Sources: []models.SourceRef{ref},
				})
			case decisionRe.MatchString(s):
				decisions = appendUnique(decisions, s)
				items = append(items, models.CompiledItem{
					ID:      "itm_" + shortHash("dec:"+s),
					Kind:    "decision",
					Text:    s,
					State:   "active",
					Origin:  "inferred",
					Sources: []models.SourceRef{ref},
				})
			}
		}
	}

	if h.Goal == "" {
		h.Goal = inferredGoal
	}
	if existing != nil {
		h.ProposedDelta = computeDelta(existing, decisions, constraints, questions, artifacts)
		// Preserve user-confirmed lists on existing handoffs; merge only new items into delta.
		h.Decisions = mergeUnique(existing.Decisions, decisions)
		h.Constraints = mergeUnique(existing.Constraints, constraints)
		h.Questions = mergeUnique(existing.Questions, questions)
		h.Acceptance = mergeUnique(existing.Acceptance, acceptance)
		h.Rejected = mergeUnique(existing.Rejected, rejected)
	} else {
		h.Decisions = decisions
		h.Constraints = constraints
		h.Questions = questions
		h.Acceptance = acceptance
		h.Rejected = rejected
	}
	h.Items = items
	h.Artifacts = artifacts

	return h, artifacts
}

func computeDelta(existing *models.Handoff, newDec, newCon, newQ []string, newArts []models.Artifact) *models.RevisionDelta {
	delta := &models.RevisionDelta{FromRevision: existing.Revision}
	oldDec := toSet(existing.Decisions)
	for _, d := range newDec {
		if !oldDec[d] {
			delta.Added = append(delta.Added, "Decision: "+d)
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
	if len(delta.Added) == 0 && len(delta.NewQuestions) == 0 && len(delta.NewArtifacts) == 0 {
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

func fallbackWorkspace(ws, title string) string {
	w := strings.TrimSpace(ws)
	if w != "" {
		return w
	}
	t := strings.ToLower(strings.TrimSpace(title))
	t = regexp.MustCompile(`[^a-z0-9-]+`).ReplaceAllString(t, "-")
	t = strings.Trim(t, "-")
	if t == "" {
		return "default-workspace"
	}
	return t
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

func mergeUnique(base, extra []string) []string {
	out := append([]string{}, base...)
	for _, e := range extra {
		out = appendUnique(out, e)
	}
	return out
}

func toSet(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, s := range list {
		m[s] = true
	}
	return m
}
