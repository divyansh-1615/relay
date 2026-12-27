package store

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/relay/companion/internal/crypto"
	"github.com/relay/companion/internal/models"
	"github.com/relay/companion/internal/retrieval"
)

func (s *Store) BindWorkspace(workspacePath, repoFingerprint, handoffID, source string, confidence float64) (*models.WorkspaceBinding, error) {
	wsPath := filepath.Clean(strings.TrimSpace(workspacePath))
	if wsPath == "" || wsPath == "." {
		return nil, fmt.Errorf("workspace_path is required")
	}
	h, err := s.GetHandoff(handoffID)
	if err != nil {
		return nil, fmt.Errorf("handoff not found: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	wsName := filepath.Base(wsPath)
	id := "bnd_" + crypto.SHA256Hex(wsPath+":"+handoffID)[:12]
	if source == "" {
		source = "manual"
	}
	if confidence <= 0 {
		confidence = 1.0
	}

	_, err = s.db.Exec(`
		INSERT INTO workspace_bindings (
			id, workspace_path, workspace_name, repo_fingerprint,
			handoff_id, conversation_id, confidence, binding_source,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(workspace_path, handoff_id) DO UPDATE SET
			repo_fingerprint = excluded.repo_fingerprint,
			confidence = excluded.confidence,
			binding_source = excluded.binding_source,
			updated_at = excluded.updated_at`,
		id, wsPath, wsName, repoFingerprint, h.ID, h.ConversationID, confidence, source, now, now,
	)
	if err != nil {
		return nil, err
	}

	return &models.WorkspaceBinding{
		ID:              id,
		WorkspacePath:   wsPath,
		WorkspaceName:   wsName,
		RepoFingerprint: repoFingerprint,
		HandoffID:       h.ID,
		ConversationID:  h.ConversationID,
		Confidence:      confidence,
		BindingSource:   source,
		CreatedAt:       now,
		UpdatedAt:       now,
	}, nil
}

func (s *Store) ResolveWorkspace(workspacePath, repoFingerprint, task string) (*models.WorkspaceResolution, error) {
	wsRaw := strings.TrimSpace(workspacePath)
	if wsRaw == "" {
		return &models.WorkspaceResolution{
			Status:  "unassigned",
			Message: "No workspace path or name provided.",
		}, nil
	}
	wsClean := filepath.Clean(wsRaw)
	wsName := strings.ToLower(filepath.Base(wsClean))
	repoFP := strings.ToLower(strings.TrimSpace(repoFingerprint))

	// 1. Check existing explicit/persisted bindings first.
	bindings, err := s.findBindings(wsClean, repoFP)
	if err != nil {
		return nil, err
	}
	if len(bindings) == 1 {
		b := bindings[0]
		h, hErr := s.GetHandoff(b.HandoffID)
		if hErr == nil {
			return &models.WorkspaceResolution{
				Status:         "bound",
				Workspace:      wsClean,
				HandoffID:      h.ID,
				ConversationID: h.ConversationID,
				Title:          h.Title,
				Confidence:     b.Confidence,
				BindingSource:  b.BindingSource,
			}, nil
		}
	} else if len(bindings) > 1 {
		var cands []models.WorkspaceCandidate
		for _, b := range bindings {
			title := b.HandoffID
			if h, hErr := s.GetHandoff(b.HandoffID); hErr == nil {
				title = h.Title
			}
			cands = append(cands, models.WorkspaceCandidate{
				HandoffID:      b.HandoffID,
				ConversationID: b.ConversationID,
				Title:          title,
				Workspace:      wsClean,
				Confidence:     b.Confidence,
				Reason:         "existing binding: " + b.BindingSource,
			})
		}
		return &models.WorkspaceResolution{
			Status:     "ambiguous",
			Workspace:  wsClean,
			Candidates: cands,
			Message:    "Multiple conversations are bound to this workspace; refusing to guess to prevent cross-project leakage.",
		}, nil
	}

	// 2. Score active handoffs using high-confidence signals.
	handoffs, err := s.ListHandoffs()
	if err != nil {
		return nil, err
	}

	var candidates []models.WorkspaceCandidate
	for _, h := range handoffs {
		score, reason, source := scoreHandoffForWorkspace(h, wsClean, wsName, repoFP)
		if score >= 0.50 {
			candidates = append(candidates, models.WorkspaceCandidate{
				HandoffID:      h.ID,
				ConversationID: h.ConversationID,
				Title:          h.Title,
				Workspace:      h.Workspace,
				Confidence:     score,
				Reason:         source + ": " + reason,
			})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Confidence > candidates[j].Confidence
	})

	if len(candidates) == 0 {
		return &models.WorkspaceResolution{
			Status:    "unassigned",
			Workspace: wsClean,
			Message:   "No Gemini conversation matched this workspace with sufficient confidence.",
		}, nil
	}

	top := candidates[0]
	isUniqueHigh := top.Confidence >= 0.75 && (len(candidates) == 1 || (top.Confidence-candidates[1].Confidence) >= 0.25)
	if isUniqueHigh {
		source := strings.SplitN(top.Reason, ":", 2)[0]
		_, _ = s.BindWorkspace(wsClean, repoFingerprint, top.HandoffID, source, top.Confidence)
		return &models.WorkspaceResolution{
			Status:         "bound",
			Workspace:      wsClean,
			HandoffID:      top.HandoffID,
			ConversationID: top.ConversationID,
			Title:          top.Title,
			Confidence:     top.Confidence,
			BindingSource:  source,
		}, nil
	}

	return &models.WorkspaceResolution{
		Status:     "ambiguous",
		Workspace:  wsClean,
		Candidates: candidates,
		Message:    "Multiple Gemini conversations plausibly match this workspace; remaining unassigned to prevent context leakage.",
	}, nil
}

func (s *Store) findBindings(wsClean, repoFP string) ([]models.WorkspaceBinding, error) {
	query := `
		SELECT id, workspace_path, workspace_name, repo_fingerprint,
		       handoff_id, conversation_id, confidence, binding_source,
		       created_at, updated_at
		FROM workspace_bindings
		WHERE workspace_path = ?`
	args := []any{wsClean}
	if repoFP != "" {
		query += ` OR (repo_fingerprint != '' AND LOWER(repo_fingerprint) = ?)`
		args = append(args, repoFP)
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.WorkspaceBinding
	for rows.Next() {
		var b models.WorkspaceBinding
		if err := rows.Scan(
			&b.ID, &b.WorkspacePath, &b.WorkspaceName, &b.RepoFingerprint,
			&b.HandoffID, &b.ConversationID, &b.Confidence, &b.BindingSource,
			&b.CreatedAt, &b.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func scoreHandoffForWorkspace(h models.Handoff, wsClean, wsName, repoFP string) (float64, string, string) {
	score := 0.0
	var reasons []string
	source := "auto_folder"

	hWS := strings.ToLower(strings.TrimSpace(h.Workspace))
	hTitle := strings.ToLower(strings.TrimSpace(h.Title))
	hGoal := strings.ToLower(strings.TrimSpace(h.Goal))
	wsLower := strings.ToLower(wsClean)

	if hWS != "" && (hWS == wsLower || hWS == wsName) {
		score = 0.85
		source = "auto_folder"
		reasons = append(reasons, "workspace field matches folder name")
	}

	if wsName != "" && len(wsName) >= 3 && !isGenericFolder(wsName) {
		if hTitle == wsName || containsWord(hTitle, wsName) {
			if score < 0.80 {
				score = 0.80
				source = "auto_title"
			} else {
				score += 0.10
			}
			reasons = append(reasons, "conversation title references workspace")
		}
		if containsWord(hGoal, wsName) {
			if score < 0.60 {
				score = 0.60
				source = "auto_folder"
			} else {
				score += 0.05
			}
			reasons = append(reasons, "goal references workspace")
		}
	}

	if wsLower != "" && strings.Contains(hGoal, wsLower) {
		score = 0.90
		source = "auto_explicit"
		reasons = append(reasons, "explicit workspace path in goal")
	}

	if repoFP != "" && (strings.Contains(hTitle, repoFP) || strings.Contains(hGoal, repoFP)) {
		score = 0.92
		source = "auto_repo"
		reasons = append(reasons, "repository fingerprint matched")
	}

	if score > 1.0 {
		score = 1.0
	}
	return score, strings.Join(reasons, "; "), source
}

func isGenericFolder(name string) bool {
	switch name {
	case "src", "app", "test", "tests", "home", "code", "work", "project", "projects", "workspace", "tmp":
		return true
	default:
		return false
	}
}

func containsWord(haystack, word string) bool {
	if haystack == "" || word == "" {
		return false
	}
	idx := strings.Index(haystack, word)
	if idx < 0 {
		return false
	}
	beforeOK := idx == 0 || !isAlphaNum(haystack[idx-1])
	end := idx + len(word)
	afterOK := end == len(haystack) || !isAlphaNum(haystack[end])
	return beforeOK && afterOK
}

func isAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func (s *Store) SyncContext(workspace, handoffID, repoFingerprint string, knownRevision int, currentTask string, tokenBudget int) (*models.SyncResult, error) {
	if tokenBudget <= 0 {
		tokenBudget = 1200
	}

	if handoffID == "" {
		res, err := s.ResolveWorkspace(workspace, repoFingerprint, currentTask)
		if err != nil {
			return nil, err
		}
		if res.Status != "bound" {
			return &models.SyncResult{
				Status:        res.Status,
				Workspace:     workspace,
				KnownRevision: knownRevision,
				Resolution:    res,
				Note:          res.Message,
			}, nil
		}
		handoffID = res.HandoffID
	}

	h, err := s.GetHandoff(handoffID)
	if err != nil {
		return nil, err
	}
	if h.Revision == 0 {
		return &models.SyncResult{
			Status:        "unassigned",
			HandoffID:     h.ID,
			Workspace:     workspace,
			KnownRevision: knownRevision,
			Note:          "Handoff has no compiled revision yet.",
		}, nil
	}

	// Check for material conflicts affecting the current task.
	materialConflicts := filterMaterialConflicts(h.Conflicts, currentTask)
	if len(materialConflicts) > 0 {
		return &models.SyncResult{
			Status:          "conflict",
			HandoffID:       h.ID,
			Workspace:       workspace,
			Revision:        h.Revision,
			KnownRevision:   knownRevision,
			CoverageStatus:  h.CoverageStatus,
			CoverageWarning: h.CoverageDesc,
			Conflicts:       materialConflicts,
			Note:            "Unresolved contradiction detected in user requirements that affects this task. Pause and clarify before proceeding.",
		}, nil
	}

	if knownRevision == h.Revision && knownRevision > 0 {
		return &models.SyncResult{
			Status:         "unchanged",
			HandoffID:      h.ID,
			Workspace:      workspace,
			Revision:       h.Revision,
			KnownRevision:  knownRevision,
			CoverageStatus: h.CoverageStatus,
			Note:           "Head revision matches known_revision.",
		}, nil
	}

	pkt := retrieval.BuildContextPacket(*h, currentTask, tokenBudget)
	provenance := collectProvenance(h.Items)

	if knownRevision > 0 && knownRevision < h.Revision {
		delta := h.ProposedDelta
		if oldSnap, err := s.GetRevision(h.ID, knownRevision); err == nil && oldSnap != nil {
			delta = computeRevisionDiff(oldSnap, h)
		}
		return &models.SyncResult{
			Status:          "delta",
			HandoffID:       h.ID,
			Workspace:       workspace,
			Revision:        h.Revision,
			KnownRevision:   knownRevision,
			CoverageStatus:  h.CoverageStatus,
			CoverageWarning: pkt.CoverageWarning,
			Provenance:      provenance,
			Delta:           delta,
			Artifacts:       pkt.Artifacts,
			Omitted:         pkt.Omitted,
			Truncated:       pkt.Truncated,
			EstimatedTokens: pkt.EstimatedTokens,
			TokenBudget:     pkt.TokenBudget,
		}, nil
	}

	return &models.SyncResult{
		Status:          "snapshot",
		HandoffID:       h.ID,
		Workspace:       workspace,
		Revision:        h.Revision,
		KnownRevision:   knownRevision,
		CoverageStatus:  h.CoverageStatus,
		CoverageWarning: pkt.CoverageWarning,
		Provenance:      provenance,
		Snapshot:        &pkt,
		Artifacts:       pkt.Artifacts,
		Omitted:         pkt.Omitted,
		Truncated:       pkt.Truncated,
		EstimatedTokens: pkt.EstimatedTokens,
		TokenBudget:     pkt.TokenBudget,
	}, nil
}

func filterMaterialConflicts(conflicts []models.ConflictItem, currentTask string) []models.ConflictItem {
	if len(conflicts) == 0 {
		return nil
	}
	taskLower := strings.ToLower(strings.TrimSpace(currentTask))
	if taskLower == "" {
		return conflicts
	}
	var matched []models.ConflictItem
	for _, c := range conflicts {
		if strings.Contains(taskLower, strings.ToLower(c.Topic)) {
			matched = append(matched, c)
			continue
		}
		for _, it := range c.Items {
			words := strings.Fields(strings.ToLower(it.Text))
			for _, w := range words {
				w = strings.Trim(w, ".,:;!?\"'()")
				if len(w) >= 4 && strings.Contains(taskLower, w) {
					matched = append(matched, c)
					break
				}
			}
		}
	}
	return matched
}

func collectProvenance(items []models.CompiledItem) []models.SourceRef {
	seen := map[string]bool{}
	var out []models.SourceRef
	for _, it := range items {
		if it.State != "active" {
			continue
		}
		for _, src := range it.Sources {
			key := fmt.Sprintf("%s:%d", src.MessageID, src.Ordinal)
			if !seen[key] {
				seen[key] = true
				out = append(out, src)
			}
		}
	}
	return out
}

func computeRevisionDiff(oldH, newH *models.Handoff) *models.RevisionDelta {
	delta := &models.RevisionDelta{FromRevision: oldH.Revision}
	oldDec := toStrSet(oldH.Decisions)
	newDec := toStrSet(newH.Decisions)
	for _, d := range newH.Decisions {
		if !oldDec[d] {
			delta.Added = append(delta.Added, "Decision: "+d)
		}
	}
	for _, d := range oldH.Decisions {
		if !newDec[d] {
			delta.Superseded = append(delta.Superseded, "Decision: "+d)
		}
	}
	oldCon := toStrSet(oldH.Constraints)
	for _, c := range newH.Constraints {
		if !oldCon[c] {
			delta.Added = append(delta.Added, "Constraint: "+c)
		}
	}
	oldQ := toStrSet(oldH.Questions)
	for _, q := range newH.Questions {
		if !oldQ[q] {
			delta.NewQuestions = append(delta.NewQuestions, q)
		}
	}
	oldArt := map[string]bool{}
	for _, a := range oldH.Artifacts {
		oldArt[a.Hash] = true
	}
	for _, a := range newH.Artifacts {
		if !oldArt[a.Hash] {
			delta.NewArtifacts = append(delta.NewArtifacts, a.Name)
		}
	}
	return delta
}

func toStrSet(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, s := range list {
		m[s] = true
	}
	return m
}

func (s *Store) PruneOldData(retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).Format(time.RFC3339)
	res, err := s.db.Exec("DELETE FROM handoffs WHERE updated_at < ?", cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	_, _ = s.db.Exec("DELETE FROM activity_events WHERE created_at < ?", cutoff)
	return n, nil
}

func (s *Store) GetReturnContext(conversationID string) (*models.ReturnContext, error) {
	handoffs, err := s.ListHandoffs()
	if err != nil {
		return nil, err
	}

	// Collect all recent Antigravity progress reports across all handoffs
	type agReport struct {
		Handoff models.Handoff
		Prog    *models.ProgressReport
	}
	var reports []agReport
	var primary *agReport

	for _, h := range handoffs {
		prog, _ := s.latestProgressReport(h.ID)
		if prog != nil || h.AckedRevision > 0 {
			r := agReport{Handoff: h, Prog: prog}
			reports = append(reports, r)
			if strings.TrimSpace(conversationID) != "" && h.ConversationID == strings.TrimSpace(conversationID) {
				cp := r
				primary = &cp
			}
		}
	}

	if len(reports) == 0 && len(handoffs) == 0 {
		return &models.ReturnContext{HasUpdate: false, ConversationID: conversationID}, nil
	}
	if primary == nil && len(reports) > 0 {
		cp := reports[0]
		primary = &cp
	}

	var b strings.Builder
	b.WriteString("[Relay Context]\n")
	if len(reports) > 0 {
		b.WriteString("Antigravity Activity:\n")
		for i, r := range reports {
			if i >= 5 {
				break
			}
			ws := r.Handoff.Workspace
			if ws == "" {
				ws = r.Handoff.Title
			}
			if r.Prog != nil {
				b.WriteString(fmt.Sprintf("- %s (Rev %d, %s): %s\n", ws, r.Prog.Revision, r.Prog.State, r.Prog.Summary))
				if len(r.Prog.Implemented) > 0 {
					b.WriteString("  Implemented: " + strings.Join(r.Prog.Implemented, "; ") + "\n")
				}
				if len(r.Prog.TestsRun) > 0 {
					b.WriteString("  Tests: " + strings.Join(r.Prog.TestsRun, ", ") + "\n")
				}
				if len(r.Prog.Deviations) > 0 {
					b.WriteString("  Deviations: " + strings.Join(r.Prog.Deviations, "; ") + "\n")
				}
				if len(r.Prog.Questions) > 0 {
					b.WriteString("  Questions: " + strings.Join(r.Prog.Questions, "; ") + "\n")
				}
			} else {
				b.WriteString(fmt.Sprintf("- %s (Acked Rev %d / Head Rev %d)\n", ws, r.Handoff.AckedRevision, r.Handoff.Revision))
			}
		}
	}

	// Include compact cross-chat summary across all captured Gemini conversations
	if len(handoffs) > 0 {
		b.WriteString("Captured Gemini Chats:\n")
		for i, h := range handoffs {
			if i >= 8 {
				break
			}
			goal := h.Goal
			if len(goal) > 100 {
				goal = goal[:97] + "..."
			}
			b.WriteString(fmt.Sprintf("- %s (Rev %d): %s\n", h.Title, h.Revision, goal))
		}
	}
	b.WriteString("[/Relay Context]")

	brief := strings.TrimSpace(b.String())
	digest := crypto.SHA256Hex(brief)[:16]

	ret := &models.ReturnContext{
		HasUpdate:      len(reports) > 0 || len(handoffs) > 0,
		ConversationID: conversationID,
		BriefMarkdown:  brief,
		BriefDigest:    digest,
	}
	if primary != nil {
		ret.HandoffID = primary.Handoff.ID
		ret.Workspace = primary.Handoff.Workspace
		ret.HeadRevision = primary.Handoff.Revision
		ret.AckedRevision = primary.Handoff.AckedRevision
		ret.BuildState = primary.Handoff.Build
		ret.LatestProgress = primary.Prog
	} else if len(handoffs) > 0 {
		ret.BuildState = fmt.Sprintf("%d chats synced", len(handoffs))
	}
	return ret, nil
}

func (s *Store) latestProgressReport(handoffID string) (*models.ProgressReport, error) {
	var enc string
	err := s.db.QueryRow(`
		SELECT report_json_enc FROM progress_reports
		WHERE handoff_id = ?
		ORDER BY reported_at DESC LIMIT 1`, handoffID,
	).Scan(&enc)
	if err != nil {
		return nil, err
	}
	plain, err := s.km.Decrypt(enc)
	if err != nil {
		return nil, err
	}
	var rep models.ProgressReport
	if err := json.Unmarshal([]byte(plain), &rep); err != nil {
		return nil, err
	}
	return &rep, nil
}
