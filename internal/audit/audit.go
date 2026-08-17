// Package audit provides an append-only JSONL audit logger.
package audit

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Entry is a single audit record.
type Entry struct {
	Time    time.Time `json:"time"`
	Action  string    `json:"action"`
	Subject string    `json:"subject"`
	Status  string    `json:"status"`
	Reason  string    `json:"reason,omitempty"`
}

// Logger writes JSON-encoded audit entries to an append-only destination.
type Logger struct {
	mu  sync.Mutex
	f   *os.File
	enc *json.Encoder
}

// Open creates or opens an audit log file for appending.
func Open(path string) (*Logger, error) {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create audit dir: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open audit log: %w", err)
	}
	return &Logger{f: f, enc: json.NewEncoder(f)}, nil
}

// New wraps an arbitrary writer for testing.
func New(w io.Writer) *Logger {
	return &Logger{enc: json.NewEncoder(w)}
}

// Log appends one audit entry.
func (l *Logger) Log(action, subject, status, reason string) error {
	if l == nil || l.enc == nil {
		return nil
	}
	e := Entry{Time: time.Now().UTC(), Action: action, Subject: subject, Status: status, Reason: reason}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.enc.Encode(e); err != nil {
		return fmt.Errorf("write audit entry: %w", err)
	}
	return nil
}

// Close releases the underlying file, if any.
func (l *Logger) Close() error {
	if l == nil || l.f == nil {
		return nil
	}
	return l.f.Close()
}
