package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/relay/companion/internal/compiler"
	"github.com/relay/companion/internal/crypto"
	"github.com/relay/companion/internal/models"
	"github.com/relay/companion/internal/retrieval"
)

type Store struct {
	db *sql.DB
	km *crypto.KeyManager
}

func New(db *sql.DB, km *crypto.KeyManager) *Store {
	return &Store{db: db, km: km}
}

func (s *Store) Ping() error {
	return s.db.Ping()
}

func (s *Store) RecordCapture(input models.CaptureInput) (*models.Handoff, error) {
	if strings.TrimSpace(input.ConversationID) == "" {
		return nil, errors.New("conversation_id is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)

	var existing *models.Handoff
	var existingID, existingDigest string
	err := s.db.QueryRow("SELECT id, COALESCE(content_digest, '') FROM handoffs WHERE conversation_id = ?", input.ConversationID).Scan(&existingID, &existingDigest)
	if err == nil {
		existing, _ = s.GetHandoff(existingID)
		if existing != nil {
			existing.ContentDigest = existingDigest
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	// If capture failed with no messages, record failed run without clobbering existing head.
	if input.Coverage == models.CoverageFailed && len(input.Messages) == 0 {
		if existing != nil {
			return existing, fmt.Errorf("capture failed: %s", input.CoverageReason)
		}
		return nil, fmt.Errorf("capture failed: %s", input.CoverageReason)
	}

	// Merge incremental delta messages with existing messages if IsDelta is set.
	mergedInput := input
	if input.IsDelta && existing != nil {
		existingMsgs, _ := s.listMessagesWithFingerprints(existing.ID)
		byOrdinal := make(map[int]models.CapturedMessage, len(existingMsgs)+len(input.Messages))
		for _, m := range existingMsgs {
			byOrdinal[m.Ordinal] = m
		}
		for _, m := range input.Messages {
			if m.Fingerprint == "" {
				m.Fingerprint = crypto.SHA256Hex(fmt.Sprintf("%s:%d:%s", m.Role, m.Ordinal, m.Text))
			}
			byOrdinal[m.Ordinal] = m
		}
		var merged []models.CapturedMessage
		maxOrd := 0
		for ord := range byOrdinal {
			if ord > maxOrd {
				maxOrd = ord
			}
		}
		for ord := 1; ord <= maxOrd; ord++ {
			if m, ok := byOrdinal[ord]; ok {
				merged = append(merged, m)
			}
		}
		mergedInput.Messages = merged
		if mergedInput.LoadedCount < len(merged) {
			mergedInput.LoadedCount = len(merged)
		}
	}

	newDigest := compiler.ComputeContentDigest(mergedInput.Messages, mergedInput.Artifacts)
	if existing != nil && existing.Revision > 0 && existingDigest != "" && existingDigest == newDigest {
		// Idempotent: no content change, do not advance head revision.
		return existing, nil
	}

	nextRev := 1
	if existing != nil && existing.Revision > 0 {
		nextRev = existing.Revision + 1
	}

	compiled, artifacts := compiler.CompileCapture(existing, mergedInput, nextRev)
	compiled.ContentDigest = newDigest

	snapJSON, err := json.Marshal(compiled)
	if err != nil {
		return nil, err
	}
	snapEnc, err := s.km.Encrypt(string(snapJSON))
	if err != nil {
		return nil, err
	}

	var deltaEnc string
	if compiled.ProposedDelta != nil {
		if dBytes, dErr := json.Marshal(compiled.ProposedDelta); dErr == nil {
			deltaEnc, _ = s.km.Encrypt(string(dBytes))
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var est any
	if mergedInput.EstimatedTotal != nil {
		est = *mergedInput.EstimatedTotal
	}

	if existing == nil {
		if _, err := tx.Exec(`
			INSERT INTO handoffs (
				id, conversation_id, conversation_url, title, workspace, status,
				current_revision, acked_revision, build_state, draft_json_enc,
				coverage_status, coverage_reason, loaded_count, estimated_total,
				content_digest, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, 'active', ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			compiled.ID, mergedInput.ConversationID, mergedInput.ConversationURL,
			compiled.Title, compiled.Workspace, nextRev,
			compiled.Build, snapEnc, string(mergedInput.Coverage), mergedInput.CoverageReason,
			mergedInput.LoadedCount, est, newDigest, now, now,
		); err != nil {
			return nil, fmt.Errorf("insert handoff: %w", err)
		}
	} else {
		if _, err := tx.Exec(`
			UPDATE handoffs SET
				conversation_url = ?, title = ?, status = 'active',
				current_revision = ?, build_state = ?, draft_json_enc = ?,
				coverage_status = ?, coverage_reason = ?, loaded_count = ?,
				estimated_total = ?, content_digest = ?, updated_at = ?
			WHERE id = ?`,
			mergedInput.ConversationURL, compiled.Title,
			nextRev, compiled.Build, snapEnc,
			string(mergedInput.Coverage), mergedInput.CoverageReason, mergedInput.LoadedCount,
			est, newDigest, now, compiled.ID,
		); err != nil {
			return nil, fmt.Errorf("update handoff capture: %w", err)
		}
	}

	revID := fmt.Sprintf("rev_%s_%d", compiled.ID, nextRev)
	if _, err := tx.Exec(`
		INSERT INTO revisions (id, handoff_id, revision, snapshot_json_enc, delta_json_enc, provenance_json, published_at)
		VALUES (?, ?, ?, ?, ?, '{}', ?)`,
		revID, compiled.ID, nextRev, snapEnc, deltaEnc, now,
	); err != nil {
		return nil, fmt.Errorf("insert immutable revision: %w", err)
	}

	nano := time.Now().UTC().Format(time.RFC3339Nano)
	runID := "run_" + crypto.SHA256Hex(fmt.Sprintf("%s:%s", compiled.ID, nano))[:12]
	if _, err := tx.Exec(`
		INSERT INTO capture_runs (
			id, handoff_id, coverage_status, coverage_reason, loaded_count,
			estimated_total, duration_ms, adapter_version, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		runID, compiled.ID, string(mergedInput.Coverage), mergedInput.CoverageReason,
		mergedInput.LoadedCount, est, mergedInput.DurationMs, mergedInput.AdapterVersion, now,
	); err != nil {
		return nil, fmt.Errorf("insert capture_run: %w", err)
	}

	for _, msg := range mergedInput.Messages {
		fp := msg.Fingerprint
		if fp == "" {
			fp = crypto.SHA256Hex(fmt.Sprintf("%s:%d:%s", msg.Role, msg.Ordinal, msg.Text))
		}
		msgID := msg.ID
		if msgID == "" {
			msgID = "msg_" + fp[:12]
		}
		encText, err := s.km.Encrypt(msg.Text)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`
			INSERT INTO messages (id, handoff_id, capture_run_id, ordinal, role, text_enc, fingerprint, captured_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(handoff_id, fingerprint) DO UPDATE SET
				ordinal = excluded.ordinal,
				capture_run_id = excluded.capture_run_id`,
			msgID, compiled.ID, runID, msg.Ordinal, msg.Role, encText, fp, now,
		); err != nil {
			return nil, fmt.Errorf("upsert message: %w", err)
		}
	}

	for _, art := range artifacts {
		encContent, err := s.km.Encrypt(art.Content)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`
			INSERT INTO artifacts (id, handoff_id, name, language, media_type, sha256, content_enc, source_msg_id, captured_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(handoff_id, sha256) DO NOTHING`,
			art.ID, compiled.ID, art.Name, art.Language, art.MediaType, art.Hash, encContent, art.SourceMsgID, now,
		); err != nil {
			return nil, fmt.Errorf("insert artifact: %w", err)
		}
	}

	evtID := "evt_" + crypto.SHA256Hex("cap:"+compiled.ID+":"+nano)[:12]
	detail := fmt.Sprintf("%s · Rev %d (%d messages, %s)", compiled.Title, nextRev, mergedInput.LoadedCount, mergedInput.Coverage)
	if _, err := tx.Exec(`
		INSERT INTO activity_events (id, handoff_id, icon, title, detail, created_at)
		VALUES (?, ?, 'relay', ?, ?, ?)`,
		evtID, compiled.ID, fmt.Sprintf("Auto-compiled Revision %d", nextRev), detail, now,
	); err != nil {
		return nil, fmt.Errorf("insert activity: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetHandoff(compiled.ID)
}

func (s *Store) ListHandoffs() ([]models.Handoff, error) {
	rows, err := s.db.Query(`
		SELECT id, conversation_id, title, workspace, status, current_revision,
		       acked_revision, build_state, draft_json_enc, coverage_status,
		       coverage_reason, loaded_count, estimated_total, updated_at
		FROM handoffs
		ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []models.Handoff
	for rows.Next() {
		var h models.Handoff
		var draftEnc, covReason string
		var est sql.NullInt64
		if err := rows.Scan(
			&h.ID, &h.ConversationID, &h.Title, &h.Workspace, &h.Status,
			&h.Revision, &h.AckedRevision, &h.Build, &draftEnc,
			&h.CoverageStatus, &covReason, &h.Loaded, &est, &h.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if plain, err := s.km.Decrypt(draftEnc); err == nil && plain != "" {
			var parsed models.Handoff
			if json.Unmarshal([]byte(plain), &parsed) == nil {
				parsed.ID = h.ID
				parsed.Revision = h.Revision
				parsed.AckedRevision = h.AckedRevision
				parsed.Status = h.Status
				parsed.Build = h.Build
				parsed.UpdatedAt = h.UpdatedAt
				parsed.Updated = formatRelative(h.UpdatedAt)
				h = parsed
			}
		}
		h.Updated = formatRelative(h.UpdatedAt)
		if est.Valid {
			h.Estimated = fmt.Sprintf("~%d", est.Int64)
		} else if h.Estimated == "" {
			h.Estimated = "Unknown"
		}
		list = append(list, h)
	}
	return list, rows.Err()
}

func (s *Store) GetHandoff(id string) (*models.Handoff, error) {
	var h models.Handoff
	var draftEnc, covReason string
	var est sql.NullInt64
	err := s.db.QueryRow(`
		SELECT id, conversation_id, title, workspace, status, current_revision,
		       acked_revision, build_state, draft_json_enc, coverage_status,
		       coverage_reason, loaded_count, estimated_total, updated_at
		FROM handoffs WHERE id = ?`, id,
	).Scan(
		&h.ID, &h.ConversationID, &h.Title, &h.Workspace, &h.Status,
		&h.Revision, &h.AckedRevision, &h.Build, &draftEnc,
		&h.CoverageStatus, &covReason, &h.Loaded, &est, &h.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	if plain, err := s.km.Decrypt(draftEnc); err == nil && plain != "" {
		var parsed models.Handoff
		if json.Unmarshal([]byte(plain), &parsed) == nil {
			parsed.ID = h.ID
			parsed.Revision = h.Revision
			parsed.AckedRevision = h.AckedRevision
			parsed.Status = h.Status
			parsed.Build = h.Build
			parsed.UpdatedAt = h.UpdatedAt
			parsed.CoverageStatus = h.CoverageStatus
			parsed.Loaded = h.Loaded
			h = parsed
		}
	}
	h.Updated = formatRelative(h.UpdatedAt)
	if est.Valid {
		h.Estimated = fmt.Sprintf("~%d", est.Int64)
	} else if h.Estimated == "" {
		h.Estimated = "Unknown"
	}

	arts, err := s.listArtifacts(id)
	if err == nil {
		h.Artifacts = arts
	}
	msgs, err := s.listMessages(id)
	if err == nil {
		h.Source = msgs
	}
	return &h, nil
}

func (s *Store) SaveDraft(h models.Handoff) (*models.Handoff, error) {
	if strings.TrimSpace(h.Title) == "" || strings.TrimSpace(h.Workspace) == "" {
		return nil, errors.New("title and workspace are required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	h.UpdatedAt = now
	h.Updated = "Just now"

	existing, err := s.GetHandoff(h.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	if existing != nil {
		h.Revision = existing.Revision
		h.AckedRevision = existing.AckedRevision
		h.Status = existing.Status
		h.Build = existing.Build
		h.ConversationID = existing.ConversationID
	} else {
		if h.ID == "" {
			h.ID = "h_" + crypto.SHA256Hex(h.Title+":"+now)[:12]
		}
		if h.ConversationID == "" {
			h.ConversationID = "manual_" + h.ID
		}
		h.Status = models.StatusDraft
		h.Build = "Not picked up"
		h.CoverageStatus = models.CoverageUnknown
		h.Coverage = "Manual draft"
	}

	draftJSON, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	draftEnc, err := s.km.Encrypt(string(draftJSON))
	if err != nil {
		return nil, err
	}

	if existing == nil {
		_, err = s.db.Exec(`
			INSERT INTO handoffs (
				id, conversation_id, title, workspace, status, current_revision,
				acked_revision, build_state, draft_json_enc, coverage_status,
				loaded_count, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, 0, 0, ?, ?, ?, 0, ?, ?)`,
			h.ID, h.ConversationID, h.Title, h.Workspace, string(h.Status),
			h.Build, draftEnc, string(h.CoverageStatus), now, now,
		)
	} else {
		_, err = s.db.Exec(`
			UPDATE handoffs SET title = ?, workspace = ?, draft_json_enc = ?, updated_at = ?
			WHERE id = ?`,
			h.Title, h.Workspace, draftEnc, now, h.ID,
		)
	}
	if err != nil {
		return nil, err
	}
	return s.GetHandoff(h.ID)
}

func (s *Store) PublishRevision(h models.Handoff) (*models.Handoff, error) {
	if strings.TrimSpace(h.Title) == "" || strings.TrimSpace(h.Workspace) == "" || strings.TrimSpace(h.Goal) == "" {
		return nil, errors.New("title, workspace, and goal are required to publish")
	}
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var currentRev int
	err = tx.QueryRow("SELECT current_revision FROM handoffs WHERE id = ?", h.ID).Scan(&currentRev)
	if errors.Is(err, sql.ErrNoRows) {
		if h.ID == "" {
			h.ID = "h_" + crypto.SHA256Hex(h.Title+":"+now)[:12]
		}
		if h.ConversationID == "" {
			h.ConversationID = "manual_" + h.ID
		}
		currentRev = 0
		if _, err := tx.Exec(`
			INSERT INTO handoffs (
				id, conversation_id, title, workspace, status, current_revision,
				acked_revision, build_state, draft_json_enc, coverage_status,
				loaded_count, created_at, updated_at
			) VALUES (?, ?, ?, ?, 'active', 0, 0, 'Ready · Rev 1', '{}', 'UNKNOWN', 0, ?, ?)`,
			h.ID, h.ConversationID, h.Title, h.Workspace, now, now,
		); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	nextRev := currentRev + 1
	h.Revision = nextRev
	h.Status = models.StatusActive
	h.Build = fmt.Sprintf("Update ready · Rev %d", nextRev)
	h.UpdatedAt = now
	h.Updated = "Just now"
	h.ProposedDelta = nil

	snapJSON, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	snapEnc, err := s.km.Encrypt(string(snapJSON))
	if err != nil {
		return nil, err
	}

	revID := fmt.Sprintf("rev_%s_%d", h.ID, nextRev)
	if _, err := tx.Exec(`
		INSERT INTO revisions (id, handoff_id, revision, snapshot_json_enc, provenance_json, published_at)
		VALUES (?, ?, ?, ?, '{}', ?)`,
		revID, h.ID, nextRev, snapEnc, now,
	); err != nil {
		return nil, fmt.Errorf("insert immutable revision: %w", err)
	}

	if _, err := tx.Exec(`
		UPDATE handoffs SET
			title = ?, workspace = ?, status = 'active', current_revision = ?,
			build_state = ?, draft_json_enc = ?, updated_at = ?
		WHERE id = ?`,
		h.Title, h.Workspace, nextRev, h.Build, snapEnc, now, h.ID,
	); err != nil {
		return nil, fmt.Errorf("update handoff revision: %w", err)
	}

	evtID := "evt_" + crypto.SHA256Hex(fmt.Sprintf("pub:%s:%d:%s", h.ID, nextRev, now))[:12]
	if _, err := tx.Exec(`
		INSERT INTO activity_events (id, handoff_id, icon, title, detail, created_at)
		VALUES (?, ?, 'relay', ?, ?, ?)`,
		evtID, h.ID,
		fmt.Sprintf("Revision %d published", nextRev),
		fmt.Sprintf("%s · Immutable snapshot recorded.", h.Title),
		now,
	); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetHandoff(h.ID)
}

func (s *Store) GetRevision(handoffID string, revision int) (*models.Handoff, error) {
	var snapEnc string
	var pubAt string
	err := s.db.QueryRow(`
		SELECT snapshot_json_enc, published_at FROM revisions
		WHERE handoff_id = ? AND revision = ?`, handoffID, revision,
	).Scan(&snapEnc, &pubAt)
	if err != nil {
		return nil, err
	}
	plain, err := s.km.Decrypt(snapEnc)
	if err != nil {
		return nil, err
	}
	var h models.Handoff
	if err := json.Unmarshal([]byte(plain), &h); err != nil {
		return nil, err
	}
	h.Revision = revision
	h.UpdatedAt = pubAt
	h.Artifacts, _ = s.listArtifacts(handoffID)
	return &h, nil
}

func (s *Store) AcknowledgeRevision(handoffID string, revision int, consumerID string) (*models.Acknowledgement, error) {
	if consumerID == "" {
		consumerID = "antigravity"
	}
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRow("SELECT COUNT(1) FROM revisions WHERE handoff_id = ? AND revision = ?", handoffID, revision).Scan(&exists); err != nil || exists == 0 {
		return nil, fmt.Errorf("revision %d not found for handoff %s", revision, handoffID)
	}

	var title string
	_ = tx.QueryRow("SELECT title FROM handoffs WHERE id = ?", handoffID).Scan(&title)

	ackID := "ack_" + crypto.SHA256Hex(fmt.Sprintf("%s:%d:%s:%s", handoffID, revision, consumerID, now))[:12]
	if _, err := tx.Exec(`
		INSERT INTO acknowledgements (id, handoff_id, revision, consumer_id, acked_at)
		VALUES (?, ?, ?, ?, ?)`,
		ackID, handoffID, revision, consumerID, now,
	); err != nil {
		return nil, err
	}

	buildState := fmt.Sprintf("Building · Rev %d", revision)
	if _, err := tx.Exec(`
		UPDATE handoffs SET acked_revision = ?, build_state = ?, updated_at = ?
		WHERE id = ?`,
		revision, buildState, now, handoffID,
	); err != nil {
		return nil, err
	}

	evtID := "evt_" + crypto.SHA256Hex("ack:"+ackID)[:12]
	if _, err := tx.Exec(`
		INSERT INTO activity_events (id, handoff_id, icon, title, detail, created_at)
		VALUES (?, ?, 'activity', ?, ?, ?)`,
		evtID, handoffID,
		fmt.Sprintf("Antigravity acknowledged Revision %d", revision),
		fmt.Sprintf("%s · Consumer %s confirmed.", title, consumerID),
		now,
	); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &models.Acknowledgement{
		HandoffID:  handoffID,
		Revision:   revision,
		ConsumerID: consumerID,
		AckedAt:    now,
	}, nil
}

func (s *Store) ReportProgress(rep models.ProgressReport) error {
	now := time.Now().UTC().Format(time.RFC3339)
	rep.ReportedAt = now
	if rep.ConsumerID == "" {
		rep.ConsumerID = "antigravity"
	}

	raw, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	enc, err := s.km.Encrypt(string(raw))
	if err != nil {
		return err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var title string
	if err := tx.QueryRow("SELECT title FROM handoffs WHERE id = ?", rep.HandoffID).Scan(&title); err != nil {
		return err
	}

	repID := "prg_" + crypto.SHA256Hex(fmt.Sprintf("%s:%d:%s:%s", rep.HandoffID, rep.Revision, rep.State, now))[:12]
	if _, err := tx.Exec(`
		INSERT INTO progress_reports (id, handoff_id, revision, consumer_id, state, report_json_enc, reported_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		repID, rep.HandoffID, rep.Revision, rep.ConsumerID, rep.State, enc, now,
	); err != nil {
		return err
	}

	newStatus := "active"
	buildState := fmt.Sprintf("Building · Rev %d", rep.Revision)
	icon := "activity"
	evtTitle := fmt.Sprintf("%s progress: %s", title, rep.State)

	switch rep.State {
	case "blocked":
		buildState = fmt.Sprintf("Blocked · Rev %d", rep.Revision)
		icon = "alert"
	case "failed":
		buildState = fmt.Sprintf("Failed · Rev %d", rep.Revision)
		icon = "alert"
	case "completed":
		newStatus = "complete"
		buildState = fmt.Sprintf("Completed · Rev %d", rep.Revision)
		icon = "check"
		evtTitle = fmt.Sprintf("%s completed", title)
	}

	if _, err := tx.Exec(`
		UPDATE handoffs SET status = ?, build_state = ?, updated_at = ?
		WHERE id = ?`,
		newStatus, buildState, now, rep.HandoffID,
	); err != nil {
		return err
	}

	evtID := "evt_" + crypto.SHA256Hex("prg:"+repID)[:12]
	if _, err := tx.Exec(`
		INSERT INTO activity_events (id, handoff_id, icon, title, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		evtID, rep.HandoffID, icon, evtTitle, rep.Summary, now,
	); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) GetArtifact(handoffID, ref string) (*models.Artifact, error) {
	var a models.Artifact
	var enc string
	err := s.db.QueryRow(`
		SELECT id, handoff_id, name, language, media_type, sha256, content_enc, source_msg_id, captured_at
		FROM artifacts
		WHERE handoff_id = ? AND (id = ? OR sha256 = ? OR name = ?)
		LIMIT 1`,
		handoffID, ref, ref, ref,
	).Scan(&a.ID, &a.HandoffID, &a.Name, &a.Language, &a.MediaType, &a.Hash, &enc, &a.SourceMsgID, &a.CapturedAt)
	if err != nil {
		return nil, err
	}
	plain, err := s.km.Decrypt(enc)
	if err != nil {
		return nil, err
	}
	a.Content = plain
	return &a, nil
}

func (s *Store) SearchEvidence(handoffID, query, role string, limit int) ([]retrieval.SearchResult, error) {
	msgs, err := s.listMessages(handoffID)
	if err != nil {
		return nil, err
	}
	return retrieval.SearchMessages(msgs, query, role, limit), nil
}

func (s *Store) ListActivity(limit int) ([]models.ActivityEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
		SELECT id, COALESCE(handoff_id, ''), icon, title, detail, created_at
		FROM activity_events
		ORDER BY created_at DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []models.ActivityEvent
	for rows.Next() {
		var e models.ActivityEvent
		if err := rows.Scan(&e.ID, &e.HandoffID, &e.Icon, &e.Title, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Time = formatRelative(e.CreatedAt)
		list = append(list, e)
	}
	return list, rows.Err()
}

func (s *Store) DeleteHandoff(id string) error {
	res, err := s.db.Exec("DELETE FROM handoffs WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) DeleteAll() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, tbl := range []string{"activity_events", "progress_reports", "acknowledgements", "revisions", "artifacts", "messages", "capture_runs", "handoffs"} {
		if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ExportHandoff(id string) (map[string]any, error) {
	h, err := s.GetHandoff(id)
	if err != nil {
		return nil, err
	}
	arts, _ := s.listArtifactsWithContent(id)
	h.Artifacts = arts
	return map[string]any{
		"schema_version": "1.0",
		"exported_at":    time.Now().UTC().Format(time.RFC3339),
		"handoff":        h,
	}, nil
}

func (s *Store) ExportAll() (map[string]any, error) {
	handoffs, err := s.ListHandoffs()
	if err != nil {
		return nil, err
	}
	var full []models.Handoff
	for _, h := range handoffs {
		if item, err := s.GetHandoff(h.ID); err == nil {
			item.Artifacts, _ = s.listArtifactsWithContent(h.ID)
			full = append(full, *item)
		}
	}
	activity, _ := s.ListActivity(200)
	return map[string]any{
		"schema_version": "1.0",
		"exported_at":    time.Now().UTC().Format(time.RFC3339),
		"handoffs":       full,
		"activity":       activity,
	}, nil
}

func (s *Store) listArtifacts(handoffID string) ([]models.Artifact, error) {
	rows, err := s.db.Query(`
		SELECT id, handoff_id, name, language, media_type, sha256, source_msg_id, captured_at
		FROM artifacts WHERE handoff_id = ? ORDER BY captured_at ASC`, handoffID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []models.Artifact
	for rows.Next() {
		var a models.Artifact
		if err := rows.Scan(&a.ID, &a.HandoffID, &a.Name, &a.Language, &a.MediaType, &a.Hash, &a.SourceMsgID, &a.CapturedAt); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *Store) listArtifactsWithContent(handoffID string) ([]models.Artifact, error) {
	rows, err := s.db.Query(`
		SELECT id, handoff_id, name, language, media_type, sha256, content_enc, source_msg_id, captured_at
		FROM artifacts WHERE handoff_id = ? ORDER BY captured_at ASC`, handoffID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []models.Artifact
	for rows.Next() {
		var a models.Artifact
		var enc string
		if err := rows.Scan(&a.ID, &a.HandoffID, &a.Name, &a.Language, &a.MediaType, &a.Hash, &enc, &a.SourceMsgID, &a.CapturedAt); err != nil {
			return nil, err
		}
		a.Content, _ = s.km.Decrypt(enc)
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *Store) listMessages(handoffID string) ([]models.SourceMsg, error) {
	rows, err := s.db.Query(`
		SELECT id, ordinal, role, text_enc
		FROM messages WHERE handoff_id = ? ORDER BY ordinal ASC`, handoffID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []models.SourceMsg
	for rows.Next() {
		var m models.SourceMsg
		var enc string
		if err := rows.Scan(&m.ID, &m.Ordinal, &m.Role, &enc); err != nil {
			return nil, err
		}
		m.Text, _ = s.km.Decrypt(enc)
		list = append(list, m)
	}
	return list, rows.Err()
}

func (s *Store) listMessagesWithFingerprints(handoffID string) ([]models.CapturedMessage, error) {
	rows, err := s.db.Query(`
		SELECT id, ordinal, role, text_enc, fingerprint, captured_at
		FROM messages WHERE handoff_id = ? ORDER BY ordinal ASC`, handoffID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []models.CapturedMessage
	for rows.Next() {
		var m models.CapturedMessage
		var enc string
		if err := rows.Scan(&m.ID, &m.Ordinal, &m.Role, &enc, &m.Fingerprint, &m.CapturedAt); err != nil {
			return nil, err
		}
		m.Text, _ = s.km.Decrypt(enc)
		list = append(list, m)
	}
	return list, rows.Err()
}

func formatRelative(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "Just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	default:
		return t.Local().Format("Jan 2")
	}
}
