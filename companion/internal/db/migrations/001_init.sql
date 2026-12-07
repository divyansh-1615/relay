CREATE TABLE IF NOT EXISTS schema_migrations (
  version INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  applied_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS handoffs (
  id TEXT PRIMARY KEY,
  conversation_id TEXT NOT NULL,
  conversation_url TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  workspace TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'draft',
  current_revision INTEGER NOT NULL DEFAULT 0,
  acked_revision INTEGER NOT NULL DEFAULT 0,
  build_state TEXT NOT NULL DEFAULT 'Not picked up',
  draft_json_enc TEXT NOT NULL,
  coverage_status TEXT NOT NULL DEFAULT 'UNKNOWN',
  coverage_reason TEXT NOT NULL DEFAULT '',
  loaded_count INTEGER NOT NULL DEFAULT 0,
  estimated_total INTEGER,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_handoffs_conversation ON handoffs(conversation_id);
CREATE INDEX IF NOT EXISTS idx_handoffs_status ON handoffs(status);

CREATE TABLE IF NOT EXISTS capture_runs (
  id TEXT PRIMARY KEY,
  handoff_id TEXT NOT NULL REFERENCES handoffs(id) ON DELETE CASCADE,
  coverage_status TEXT NOT NULL,
  coverage_reason TEXT NOT NULL DEFAULT '',
  loaded_count INTEGER NOT NULL,
  estimated_total INTEGER,
  duration_ms INTEGER NOT NULL,
  adapter_version TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS messages (
  id TEXT PRIMARY KEY,
  handoff_id TEXT NOT NULL REFERENCES handoffs(id) ON DELETE CASCADE,
  capture_run_id TEXT NOT NULL REFERENCES capture_runs(id) ON DELETE CASCADE,
  ordinal INTEGER NOT NULL,
  role TEXT NOT NULL,
  text_enc TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  captured_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_messages_handoff ON messages(handoff_id, ordinal);
CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_fingerprint ON messages(handoff_id, fingerprint);

CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
  message_id UNINDEXED,
  handoff_id UNINDEXED,
  role UNINDEXED,
  body,
  tokenize='porter unicode61'
);

CREATE TABLE IF NOT EXISTS artifacts (
  id TEXT PRIMARY KEY,
  handoff_id TEXT NOT NULL REFERENCES handoffs(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  language TEXT NOT NULL DEFAULT '',
  media_type TEXT NOT NULL DEFAULT 'text/plain',
  sha256 TEXT NOT NULL,
  content_enc TEXT NOT NULL,
  source_msg_id TEXT NOT NULL DEFAULT '',
  captured_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_artifacts_handoff_hash ON artifacts(handoff_id, sha256);

CREATE TABLE IF NOT EXISTS revisions (
  id TEXT PRIMARY KEY,
  handoff_id TEXT NOT NULL REFERENCES handoffs(id) ON DELETE CASCADE,
  revision INTEGER NOT NULL,
  snapshot_json_enc TEXT NOT NULL,
  provenance_json TEXT NOT NULL,
  published_at TEXT NOT NULL,
  UNIQUE(handoff_id, revision)
);

CREATE TABLE IF NOT EXISTS acknowledgements (
  id TEXT PRIMARY KEY,
  handoff_id TEXT NOT NULL REFERENCES handoffs(id) ON DELETE CASCADE,
  revision INTEGER NOT NULL,
  consumer_id TEXT NOT NULL,
  acked_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_acks_handoff ON acknowledgements(handoff_id, acked_at DESC);

CREATE TABLE IF NOT EXISTS progress_reports (
  id TEXT PRIMARY KEY,
  handoff_id TEXT NOT NULL REFERENCES handoffs(id) ON DELETE CASCADE,
  revision INTEGER NOT NULL,
  consumer_id TEXT NOT NULL,
  state TEXT NOT NULL,
  report_json_enc TEXT NOT NULL,
  reported_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS activity_events (
  id TEXT PRIMARY KEY,
  handoff_id TEXT REFERENCES handoffs(id) ON DELETE CASCADE,
  icon TEXT NOT NULL,
  title TEXT NOT NULL,
  detail TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_activity_created ON activity_events(created_at DESC);
