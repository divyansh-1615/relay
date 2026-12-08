ALTER TABLE handoffs ADD COLUMN content_digest TEXT NOT NULL DEFAULT '';

ALTER TABLE revisions ADD COLUMN delta_json_enc TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS workspace_bindings (
  id TEXT PRIMARY KEY,
  workspace_path TEXT NOT NULL,
  workspace_name TEXT NOT NULL,
  repo_fingerprint TEXT NOT NULL DEFAULT '',
  handoff_id TEXT NOT NULL REFERENCES handoffs(id) ON DELETE CASCADE,
  conversation_id TEXT NOT NULL,
  confidence REAL NOT NULL DEFAULT 1.0,
  binding_source TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(workspace_path, handoff_id)
);

CREATE INDEX IF NOT EXISTS idx_bindings_workspace ON workspace_bindings(workspace_path);
CREATE INDEX IF NOT EXISTS idx_bindings_handoff ON workspace_bindings(handoff_id);
CREATE INDEX IF NOT EXISTS idx_bindings_conv ON workspace_bindings(conversation_id);
