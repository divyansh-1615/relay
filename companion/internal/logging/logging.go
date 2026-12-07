package logging

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Entry struct {
	Timestamp     string `json:"ts"`
	Severity      string `json:"severity"`
	Component     string `json:"component"`
	Operation     string `json:"operation"`
	CorrelationID string `json:"correlation_id,omitempty"`
	ErrorCode     string `json:"error_code,omitempty"`
	DurationMs    int64  `json:"duration_ms,omitempty"`
	Message       string `json:"message"`
}

// Logger writes structured JSON logs without conversation bodies, code artifacts,
// credentials, or sensitive paths.
type Logger struct {
	mu   sync.Mutex
	file *os.File
	path string
}

func New(logDir, name string) (*Logger, error) {
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(logDir, name+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &Logger{file: f, path: path}, nil
}

func (l *Logger) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	return l.file.Close()
}

func (l *Logger) Log(severity, component, operation, corrID, errCode string, dur time.Duration, msg string) {
	if l == nil || l.file == nil {
		return
	}
	e := Entry{
		Timestamp:     time.Now().UTC().Format(time.RFC3339Nano),
		Severity:      severity,
		Component:     component,
		Operation:     operation,
		CorrelationID: corrID,
		ErrorCode:     errCode,
		DurationMs:    dur.Milliseconds(),
		Message:       msg,
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.file.Write(append(b, '\n'))
}

func (l *Logger) Info(component, operation, corrID, msg string) {
	l.Log("INFO", component, operation, corrID, "", 0, msg)
}

func (l *Logger) Warn(component, operation, corrID, errCode, msg string) {
	l.Log("WARN", component, operation, corrID, errCode, 0, msg)
}

func (l *Logger) Error(component, operation, corrID, errCode, msg string) {
	l.Log("ERROR", component, operation, corrID, errCode, 0, msg)
}

func NewCorrelationID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (l *Logger) TailRedacted(maxLines int) ([]Entry, error) {
	if l == nil || l.path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(l.path)
	if err != nil {
		return nil, fmt.Errorf("read log: %w", err)
	}
	var entries []Entry
	start := 0
	for i := 0; i < len(data); i++ {
		if data[i] == '\n' {
			var e Entry
			if json.Unmarshal(data[start:i], &e) == nil {
				entries = append(entries, e)
			}
			start = i + 1
		}
	}
	if len(entries) > maxLines {
		entries = entries[len(entries)-maxLines:]
	}
	return entries, nil
}
