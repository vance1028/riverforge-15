// Package manifest loads the artist/member academic resource list and matches works.
package manifest

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strings"
)

// Entry is a single expected work from the academic resource list.
type Entry struct {
	Edition    string
	Author     string
	WorkNumber string
	MemberID   string
	Title      string
}

// Manifest is an indexed collection of expected works.
type Manifest struct {
	entries []Entry
	byKey   map[string]Entry
}

// Load reads a manifest CSV file from disk.
func Load(path string) (*Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open manifest %q: %w", path, err)
	}
	defer f.Close()
	return LoadFrom(f)
}

// LoadFrom reads a manifest from any io.Reader.
func LoadFrom(r io.Reader) (*Manifest, error) {
	rd := csv.NewReader(r)
	rd.FieldsPerRecord = -1
	rd.TrimLeadingSpace = true
	header, err := rd.Read()
	if err != nil {
		return nil, fmt.Errorf("read manifest header: %w", err)
	}
	idx := indexHeader(header)
	m := &Manifest{byKey: map[string]Entry{}}
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read manifest row: %w", err)
		}
		e := Entry{
			Edition:    field(rec, idx, "edition"),
			Author:     field(rec, idx, "author"),
			WorkNumber: normalizeWork(field(rec, idx, "work_number")),
			MemberID:   field(rec, idx, "member_id"),
			Title:      field(rec, idx, "title"),
		}
		if e.Edition == "" || e.Author == "" || e.WorkNumber == "" {
			return nil, fmt.Errorf("manifest row missing required field: %v", rec)
		}
		key := Key(e.Edition, e.Author, e.WorkNumber)
		if _, dup := m.byKey[key]; dup {
			return nil, fmt.Errorf("duplicate manifest entry for %s/%s/%s", e.Edition, e.Author, e.WorkNumber)
		}
		m.entries = append(m.entries, e)
		m.byKey[key] = e
	}
	return m, nil
}

func indexHeader(h []string) map[string]int {
	m := make(map[string]int, len(h))
	for i, c := range h {
		m[strings.ToLower(strings.TrimSpace(c))] = i
	}
	return m
}

func field(rec []string, idx map[string]int, name string) string {
	i, ok := idx[name]
	if !ok || i >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[i])
}

// normalizeWork strips leading zeros to match the parser normalization.
func normalizeWork(w string) string {
	s := strings.TrimLeft(w, "0")
	if s == "" {
		return "0"
	}
	return s
}

// Key returns a stable composite key for a work.
func Key(edition, author, work string) string {
	return edition + "\x00" + author + "\x00" + work
}

// Entries returns all manifest entries in file order.
func (m *Manifest) Entries() []Entry { return m.entries }

// Lookup finds a manifest entry by edition, author and work number.
func (m *Manifest) Lookup(edition, author, work string) (Entry, bool) {
	e, ok := m.byKey[Key(edition, author, work)]
	return e, ok
}

// Size returns the number of manifest entries.
func (m *Manifest) Size() int { return len(m.entries) }
