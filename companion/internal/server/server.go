package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/relay/companion/internal/config"
	"github.com/relay/companion/internal/installer"
	"github.com/relay/companion/internal/logging"
	"github.com/relay/companion/internal/models"
	"github.com/relay/companion/internal/retrieval"
	"github.com/relay/companion/internal/store"
	"github.com/relay/companion/internal/ui"
)

type Server struct {
	store       *store.Store
	logger      *logging.Logger
	paths       config.Paths
	token       string
	port        int
	binaryPath  string
	allowedHost map[string]bool
}

func New(st *store.Store, lg *logging.Logger, paths config.Paths, token string, port int, binaryPath string) *Server {
	return &Server{
		store:      st,
		logger:     lg,
		paths:      paths,
		token:      token,
		port:       port,
		binaryPath: binaryPath,
		allowedHost: map[string]bool{
			fmt.Sprintf("127.0.0.1:%d", port): true,
			fmt.Sprintf("localhost:%d", port): true,
		},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleUI)
	mux.HandleFunc("/adapter.js", s.handleAdapter)
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/bootstrap", s.requireAuth(s.handleBootstrap))
	mux.HandleFunc("/api/handoffs/draft", s.requireAuth(s.handleSaveDraft))
	mux.HandleFunc("/api/handoffs/publish", s.requireAuth(s.handlePublish))
	mux.HandleFunc("/api/handoffs/capture", s.requireAuth(s.handleCapture))
	mux.HandleFunc("/api/handoffs/export", s.requireAuth(s.handleExport))
	mux.HandleFunc("/api/handoffs/delete", s.requireAuth(s.handleDelete))
	mux.HandleFunc("/api/handoffs/search", s.requireAuth(s.handleSearch))
	mux.HandleFunc("/api/handoffs/artifact", s.requireAuth(s.handleArtifact))
	mux.HandleFunc("/api/handoffs/acknowledge", s.requireAuth(s.handleAcknowledge))
	mux.HandleFunc("/api/connections/check", s.requireAuth(s.handleCheckConnection))
	mux.HandleFunc("/api/connections/repair", s.requireAuth(s.handleRepair))
	mux.HandleFunc("/api/diagnostics", s.requireAuth(s.handleDiagnostics))
	mux.HandleFunc("/api/data/delete-all", s.requireAuth(s.handleDeleteAll))

	return s.securityMiddleware(mux)
}

func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.allowedHost[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}

		if origin := r.Header.Get("Origin"); origin != "" {
			expected1 := fmt.Sprintf("http://127.0.0.1:%d", s.port)
			expected2 := fmt.Sprintf("http://localhost:%d", s.port)
			if origin != expected1 && origin != expected2 {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}

		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-Relay-Token")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	}
}

func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	html := strings.Replace(ui.IndexHTML, "</head>", fmt.Sprintf(`  <meta name="relay-token" content="%s">`+"\n</head>", s.token), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, html)
}

func (s *Server) handleAdapter(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	_, _ = io.WriteString(w, ui.AdapterJS)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	err := s.store.Ping()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "database unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": "running", "version": "1.0.0"})
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	handoffs, err := s.store.ListHandoffs()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if handoffs == nil {
		handoffs = []models.Handoff{}
	}
	activity, err := s.store.ListActivity(50)
	if err != nil {
		activity = []models.ActivityEvent{}
	}
	if activity == nil {
		activity = []models.ActivityEvent{}
	}
	conns := installer.CheckConnections(s.binaryPath, s.paths, s.store.Ping() == nil)
	writeJSON(w, http.StatusOK, models.BootstrapPayload{
		Handoffs:    handoffs,
		Activity:    activity,
		Connections: conns,
	})
}

func (s *Server) handleSaveDraft(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var h models.Handoff
	if err := decodeJSONLimited(r.Body, &h, 2<<20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	saved, err := s.store.SaveDraft(h)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handoff": saved})
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var h models.Handoff
	if err := decodeJSONLimited(r.Body, &h, 2<<20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	pub, err := s.store.PublishRevision(h)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handoff": pub})
}

func (s *Server) handleCapture(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input models.CaptureInput
	if err := decodeJSONLimited(r.Body, &input, 4<<20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	h, err := s.store.RecordCapture(input)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handoff": h})
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	var data map[string]any
	var err error
	if id == "" || id == "all" {
		data, err = s.store.ExportAll()
	} else {
		data, err = s.store.ExportHandoff(id)
	}
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSONLimited(r.Body, &req, 64*1024); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.DeleteHandoff(req.ID); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": req.ID})
}

func (s *Server) handleDeleteAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := s.store.DeleteAll(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted_all": true})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	hid := r.URL.Query().Get("handoff_id")
	q := r.URL.Query().Get("q")
	role := r.URL.Query().Get("role")
	results, err := s.store.SearchEvidence(hid, q, role, 25)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if results == nil {
		results = []retrieval.SearchResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleArtifact(w http.ResponseWriter, r *http.Request) {
	hid := r.URL.Query().Get("handoff_id")
	ref := r.URL.Query().Get("ref")
	art, err := s.store.GetArtifact(hid, ref)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "artifact not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifact": art})
}

func (s *Server) handleAcknowledge(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		HandoffID  string `json:"handoff_id"`
		Revision   int    `json:"revision"`
		ConsumerID string `json:"consumer_id"`
	}
	if err := decodeJSONLimited(r.Body, &req, 64*1024); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	ack, err := s.store.AcknowledgeRevision(req.HandoffID, req.Revision, req.ConsumerID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"acknowledgement": ack})
}

func (s *Server) handleCheckConnection(w http.ResponseWriter, r *http.Request) {
	conns := installer.CheckConnections(s.binaryPath, s.paths, s.store.Ping() == nil)
	writeJSON(w, http.StatusOK, map[string]any{"connections": conns})
}

func (s *Server) handleRepair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	settings, _ := config.LoadSettings(s.paths)
	if err := installer.Install(s.binaryPath, settings.ExtensionID, s.paths); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	conns := installer.CheckConnections(s.binaryPath, s.paths, s.store.Ping() == nil)
	writeJSON(w, http.StatusOK, map[string]any{"repaired": true, "connections": conns})
}

func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	conns := installer.CheckConnections(s.binaryPath, s.paths, s.store.Ping() == nil)
	logs, _ := s.logger.TailRedacted(30)
	writeJSON(w, http.StatusOK, map[string]any{
		"product":     "Relay",
		"version":     "1.0.0",
		"os":          runtime.GOOS,
		"arch":        runtime.GOARCH,
		"checked_at":  time.Now().UTC().Format(time.RFC3339),
		"connections": conns,
		"recent_logs": logs,
	})
}

func decodeJSONLimited(r io.Reader, dst any, maxBytes int64) error {
	lr := io.LimitReader(r, maxBytes+1)
	raw, err := io.ReadAll(lr)
	if err != nil {
		return err
	}
	if int64(len(raw)) > maxBytes {
		return errors.New("request body exceeds maximum size")
	}
	return json.Unmarshal(raw, dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func ResolveBinaryPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "relay-companion"
	}
	return exe
}
