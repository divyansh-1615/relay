package models

type CoverageStatus string

const (
	CoverageComplete CoverageStatus = "COMPLETE"
	CoveragePartial  CoverageStatus = "PARTIAL"
	CoverageUnknown  CoverageStatus = "UNKNOWN"
	CoverageFailed   CoverageStatus = "FAILED"
)

type HandoffStatus string

const (
	StatusDraft    HandoffStatus = "draft"
	StatusReview   HandoffStatus = "review"
	StatusActive   HandoffStatus = "active"
	StatusComplete HandoffStatus = "complete"
)

type SourceRef struct {
	MessageID string `json:"message_id"`
	Ordinal   int    `json:"ordinal"`
	Role      string `json:"role"`
	Excerpt   string `json:"excerpt,omitempty"`
}

type CompiledItem struct {
	ID         string      `json:"id"`
	Kind       string      `json:"kind"` // decision, constraint, requirement, rejected, question, acceptance, task
	Text       string      `json:"text"`
	State      string      `json:"state"` // active, proposed, superseded, rejected
	Origin     string      `json:"origin"` // inferred, user
	SupersededBy string    `json:"superseded_by,omitempty"`
	Sources    []SourceRef `json:"sources,omitempty"`
}

type Artifact struct {
	ID          string `json:"id"`
	HandoffID   string `json:"handoff_id"`
	Name        string `json:"name"`
	Language    string `json:"language"`
	MediaType   string `json:"media_type"`
	Hash        string `json:"hash"` // SHA-256 hex
	Content     string `json:"content,omitempty"`
	SourceMsgID string `json:"source_msg_id,omitempty"`
	CapturedAt  string `json:"captured_at"`
}

type CapturedMessage struct {
	ID         string `json:"id"`
	Ordinal    int    `json:"ordinal"`
	Role       string `json:"role"` // user, assistant
	Text       string `json:"text"`
	Fingerprint string `json:"fingerprint"`
	CapturedAt string `json:"captured_at"`
}

type CaptureInput struct {
	ConversationID  string            `json:"conversation_id"`
	ConversationURL string            `json:"conversation_url"`
	Title           string            `json:"title"`
	Workspace       string            `json:"workspace"`
	Coverage        CoverageStatus    `json:"coverage"`
	CoverageReason  string            `json:"coverage_reason,omitempty"`
	LoadedCount     int               `json:"loaded_count"`
	EstimatedTotal  *int              `json:"estimated_total,omitempty"`
	DurationMs      int64             `json:"duration_ms"`
	AdapterVersion  string            `json:"adapter_version"`
	Messages        []CapturedMessage `json:"messages"`
	Artifacts       []Artifact        `json:"artifacts"`
}

type Handoff struct {
	ID               string         `json:"id"`
	ConversationID   string         `json:"conversation_id"`
	Title            string         `json:"title"`
	Workspace        string         `json:"workspace"`
	Status           HandoffStatus  `json:"status"`
	Revision         int            `json:"revision"`
	AckedRevision    int            `json:"acked_revision"`
	Build            string         `json:"build"`
	Updated          string         `json:"updated"`
	UpdatedAt        string         `json:"updated_at"`
	Goal             string         `json:"goal"`
	Decisions        []string       `json:"decisions"`
	Constraints      []string       `json:"constraints"`
	Questions        []string       `json:"questions"`
	Acceptance       []string       `json:"acceptance"`
	Rejected         []string       `json:"rejected,omitempty"`
	Items            []CompiledItem `json:"items,omitempty"`
	Loaded           int            `json:"loaded"`
	Estimated        string         `json:"estimated"`
	Coverage         string         `json:"coverage"`
	CoverageStatus   CoverageStatus `json:"coverage_status"`
	CoverageDesc     string         `json:"coverage_description,omitempty"`
	Artifacts        []Artifact     `json:"artifacts"`
	Source           []SourceMsg    `json:"source"`
	ProposedDelta    *RevisionDelta `json:"proposed_delta,omitempty"`
}

type SourceMsg struct {
	ID      string `json:"id"`
	Ordinal int    `json:"ordinal"`
	Role    string `json:"role"`
	Text    string `json:"text"`
}

type RevisionDelta struct {
	FromRevision int      `json:"from_revision"`
	Added        []string `json:"added,omitempty"`
	Removed      []string `json:"removed,omitempty"`
	Changed      []string `json:"changed,omitempty"`
	Superseded   []string `json:"superseded,omitempty"`
	NewArtifacts []string `json:"new_artifacts,omitempty"`
	NewQuestions []string `json:"new_questions,omitempty"`
	Resolved     []string `json:"resolved,omitempty"`
}

type ActivityEvent struct {
	ID        string `json:"id"`
	HandoffID string `json:"handoff_id,omitempty"`
	Icon      string `json:"icon"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	Time      string `json:"time"`
	CreatedAt string `json:"created_at"`
}

type Acknowledgement struct {
	HandoffID  string `json:"handoff_id"`
	Revision   int    `json:"revision"`
	ConsumerID string `json:"consumer_id"`
	AckedAt    string `json:"acked_at"`
}

type ProgressReport struct {
	HandoffID   string   `json:"handoff_id"`
	Revision    int      `json:"revision"`
	ConsumerID  string   `json:"consumer_id"`
	State       string   `json:"state"` // started, in_progress, blocked, completed, failed
	Summary     string   `json:"summary"`
	Implemented []string `json:"implemented,omitempty"`
	TestsRun    []string `json:"tests_run,omitempty"`
	Deviations  []string `json:"deviations,omitempty"`
	Questions   []string `json:"questions,omitempty"`
	ArtifactIDs []string `json:"artifact_ids,omitempty"`
	ReportedAt  string   `json:"reported_at"`
}

type ContextPacket struct {
	HandoffID        string         `json:"handoff_id"`
	Title            string         `json:"title"`
	Workspace        string         `json:"workspace"`
	Revision         int            `json:"revision"`
	Goal             string         `json:"goal"`
	CurrentPhase     string         `json:"current_phase,omitempty"`
	ActiveDecisions  []CompiledItem `json:"active_decisions"`
	HardConstraints  []CompiledItem `json:"hard_constraints"`
	Acceptance       []CompiledItem `json:"acceptance_criteria"`
	OpenQuestions    []CompiledItem `json:"open_questions,omitempty"`
	Artifacts        []Artifact     `json:"artifacts"`
	CoverageWarning  string         `json:"coverage_warning,omitempty"`
	CoverageStatus   CoverageStatus `json:"coverage_status"`
	AvailableDetails []string       `json:"available_details"`
	TokenBudget      int            `json:"token_budget"`
	EstimatedTokens  int            `json:"estimated_tokens"`
	Tokenizer        string         `json:"tokenizer"`
	Truncated        bool           `json:"truncated"`
	Omitted          []string       `json:"omitted,omitempty"`
}

type ConnectionStatus struct {
	Service string `json:"service"`
	Status  string `json:"status"` // connected, running, disconnected, error
	Detail  string `json:"detail"`
	Checked string `json:"checked_at"`
}

type BootstrapPayload struct {
	Handoffs    []Handoff          `json:"handoffs"`
	Activity    []ActivityEvent    `json:"activity"`
	Connections []ConnectionStatus `json:"connections"`
}
