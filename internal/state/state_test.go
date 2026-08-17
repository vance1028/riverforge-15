package state

import (
	"path/filepath"
	"testing"
)

func TestStateDoneIdempotent(t *testing.T) {
	s := &State{Records: map[string]*Record{}, Version: "1"}
	s.MarkDone("/src/a", "/dst/a", "abc")
	if !s.IsProcessed("/src/a") {
		t.Error("expected /src/a processed")
	}
	r, ok := s.Get("/src/a")
	if !ok || r.Status != StatusDone {
		t.Errorf("wrong status: %+v", r)
	}
	if r.Dest != "/dst/a" || r.Checksum != "abc" {
		t.Errorf("wrong fields: %+v", r)
	}
}

func TestStateFailedAttemptsAndRetry(t *testing.T) {
	s := &State{Records: map[string]*Record{}}
	s.MarkFailed("/src/b", "ParseError", "bad name")
	s.MarkFailed("/src/b", "ParseError", "bad name")
	r, _ := s.Get("/src/b")
	if r.Attempts != 2 {
		t.Errorf("attempts: got %d want 2", r.Attempts)
	}
	if !s.ShouldRetry("/src/b", nil) {
		t.Error("empty retry set should retry all failures")
	}
	if s.ShouldRetry("/src/b", map[string]bool{"IOError": true}) {
		t.Error("should not retry ParseError when only IOError selected")
	}
	if !s.ShouldRetry("/src/b", map[string]bool{"ParseError": true}) {
		t.Error("should retry ParseError when selected")
	}
	if !s.ShouldRetry("/src/new", nil) {
		t.Error("new file should always retry")
	}
	s.MarkDone("/src/c", "/dst/c", "x")
	if s.ShouldRetry("/src/c", nil) {
		t.Error("done file should not retry")
	}
}

func TestStateSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s.MarkDone("/a", "/dst/a", "c")
	s.MarkFailed("/d", "IOError", "boom")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s2.IsProcessed("/a") {
		t.Error("expected /a processed after reload")
	}
	r, ok := s2.Get("/d")
	if !ok || r.Status != StatusFailed || r.ErrorType != "IOError" || r.Attempts != 1 {
		t.Errorf("wrong failed record after reload: %+v", r)
	}
}

func TestStateMappingsAndForget(t *testing.T) {
	s := &State{Records: map[string]*Record{}}
	s.MarkDone("/a", "/dst/a", "1")
	s.MarkDone("/b", "/dst/b", "2")
	s.MarkFailed("/c", "IOError", "x")
	if ms := s.Mappings(); len(ms) != 2 {
		t.Fatalf("mappings: got %d want 2", len(ms))
	}
	s.Forget("/a")
	if ms := s.Mappings(); len(ms) != 1 {
		t.Fatalf("mappings after forget: got %d want 1", len(ms))
	}
}
