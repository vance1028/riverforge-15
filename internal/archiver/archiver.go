// Package archiver renders destination paths and copies files per the naming template.
package archiver

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/template"
)

// ParsedInput is the template data for rendering a destination path.
type ParsedInput struct {
	Edition    string
	Author     string
	WorkNumber string
	Ext        string
}

// Archiver renders destination paths and performs the physical copy.
type Archiver struct {
	tmpl      *template.Template
	overwrite bool
}

// New creates an Archiver from a naming template and overwrite policy.
func New(tmpl string, overwrite bool) (*Archiver, error) {
	t, err := template.New("dest").Parse(tmpl)
	if err != nil {
		return nil, fmt.Errorf("parse naming template: %w", err)
	}
	return &Archiver{tmpl: t, overwrite: overwrite}, nil
}

// Dest renders the relative destination path for a parsed work.
func (a *Archiver) Dest(p ParsedInput) (string, error) {
	var buf bytes.Buffer
	if err := a.tmpl.Execute(&buf, p); err != nil {
		return "", fmt.Errorf("render dest: %w", err)
	}
	return filepath.Clean(buf.String()), nil
}

// Result describes a completed archival.
type Result struct {
	Source string
	Dest   string
	Copied bool
}

// Archive copies source to dest, honoring the overwrite policy.
func (a *Archiver) Archive(source, dest string) (*Result, error) {
	if _, err := os.Stat(dest); err == nil {
		if !a.overwrite {
			return nil, &ConflictError{Source: source, Dest: dest}
		}
		if err := os.Remove(dest); err != nil {
			return nil, fmt.Errorf("remove existing dest: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("stat dest: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir dest: %w", err)
	}
	in, err := os.Open(source)
	if err != nil {
		return nil, fmt.Errorf("open source: %w", err)
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("create dest: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dest)
		return nil, fmt.Errorf("copy: %w", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dest)
		return nil, fmt.Errorf("close dest: %w", err)
	}
	return &Result{Source: source, Dest: dest, Copied: true}, nil
}

// ConflictError indicates a destination already exists without overwrite.
type ConflictError struct {
	Source string
	Dest   string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("destination %s already exists (source %s)", e.Dest, e.Source)
}

// IsConflict reports whether err is a *ConflictError.
func IsConflict(err error) bool {
	var ce *ConflictError
	return errors.As(err, &ce)
}

// Mapping pairs a source with its archived destination for rollback.
type Mapping struct {
	Source string
	Dest   string
}

// RollbackResult records the outcome of a rollback operation.
type RollbackResult struct {
	Removed []string
	Missing []string
	Failed  map[string]error
}

// Rollback removes archived destinations listed in mappings.
func (a *Archiver) Rollback(mappings []Mapping) *RollbackResult {
	res := &RollbackResult{Failed: map[string]error{}}
	for _, m := range mappings {
		err := os.Remove(m.Dest)
		switch {
		case err == nil:
			res.Removed = append(res.Removed, m.Dest)
		case errors.Is(err, os.ErrNotExist):
			res.Missing = append(res.Missing, m.Dest)
		default:
			res.Failed[m.Dest] = err
		}
	}
	for _, m := range mappings {
		cleanupEmptyDirs(filepath.Dir(m.Dest))
	}
	return res
}

func cleanupEmptyDirs(dir string) {
	for dir != "" && dir != "." && dir != string(filepath.Separator) {
		if err := os.Remove(dir); err != nil {
			break
		}
		dir = filepath.Dir(dir)
	}
}
