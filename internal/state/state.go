// Package state tracks processed files for idempotency and rollback.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Status is the lifecycle status of a source file.
type Status string

const (
	StatusDone    Status = "done"
	StatusFailed  Status = "failed"
	StatusSkipped Status = "skipped"
)

// Record tracks the lifecycle of a single source file.
type Record struct {
	Source    string    `json:"source"`
	Dest      string    `json:"dest,omitempty"`
	Checksum  string    `json:"checksum,omitempty"`
	Status    Status    `json:"status"`
	ErrorType string    `json:"error_type,omitempty"`
	Error     string    `json:"error,omitempty"`
	Attempts  int       `json:"attempts"`
	UpdatedAt time.Time `json:"updated_at"`
}

// State is the persisted run state used for idempotency and rollback.
type State struct {
	mu      sync.Mutex
	path    string
	Records map[string]*Record `json:"records"`
	Version string             `json:"version"`
}

// Load reads state from disk; a missing file yields an empty state.
func Load(path string) (*State, error) {
	s := &State{path: path, Records: map[string]*Record{}, Version: "1"}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read state: %w", err)
	}
	if len(data) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("parse state: %w", err)
	}
	if s.Records == nil {
		s.Records = map[string]*Record{}
	}
	s.path = path
	return s, nil
}

// Save atomically writes state to disk.
func (s *State) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *State) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("rename state: %w", err)
	}
	return nil
}

// Get returns the record for source, if any.
func (s *State) Get(source string) (*Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.Records[source]
	return r, ok
}

// Set replaces the record for source.
func (s *State) Set(r *Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.UpdatedAt = time.Now().UTC()
	s.Records[r.Source] = r
}

// MarkDone records a successfully archived source.
func (s *State) MarkDone(source, dest, checksum string) {
	s.Set(&Record{Source: source, Dest: dest, Checksum: checksum, Status: StatusDone})
}

// MarkFailed records a failed source, incrementing its attempt counter.
func (s *State) MarkFailed(source, errType, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.Records[source]
	if !ok {
		r = &Record{Source: source}
		s.Records[source] = r
	}
	r.Status = StatusFailed
	r.ErrorType = errType
	r.Error = msg
	r.Attempts++
	r.UpdatedAt = time.Now().UTC()
}

// MarkSkipped records a skipped source.
func (s *State) MarkSkipped(source, reason string) {
	s.Set(&Record{Source: source, Status: StatusSkipped, Error: reason})
}

// IsProcessed reports whether source was already archived successfully.
func (s *State) IsProcessed(source string) bool {
	r, ok := s.Get(source)
	return ok && r.Status == StatusDone
}

// ShouldRetry reports whether a source should be (re)processed this run.
// An empty retrySet retries all failures; a non-empty set retries only
// matching error types. New files are always retried.
func (s *State) ShouldRetry(source string, retrySet map[string]bool) bool {
	r, ok := s.Get(source)
	if !ok {
		return true
	}
	if r.Status == StatusDone || r.Status == StatusSkipped {
		return false
	}
	if len(retrySet) == 0 {
		return true
	}
	return retrySet[r.ErrorType]
}

// Mappings returns done records sorted by destination for rollback.
func (s *State) Mappings() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Record, 0, len(s.Records))
	for _, r := range s.Records {
		if r.Status == StatusDone && r.Dest != "" {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dest < out[j].Dest })
	return out
}

// Forget removes the record for source (used after rollback).
func (s *State) Forget(source string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Records, source)
}
