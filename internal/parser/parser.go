// Package parser extracts edition, author and work number from collection filenames.
package parser

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
)

// Parsed holds the metadata extracted from a single collection filename.
type Parsed struct {
	Edition    string
	Author     string
	WorkNumber string
	Ext        string
	Raw        string
}

// nameRe matches the convention <edition>[届]<sep><author><sep><work>.<ext>.
// Authors may contain CJK characters, latin letters and the middle dot "·".
var nameRe = regexp.MustCompile(`^(\d+)届?[_\-]([\p{Han}A-Za-z·]+)[_\-](\d+)\.([A-Za-z0-9]+)$`)

// Parse extracts structured metadata from a collection filename.
func Parse(name string) (*Parsed, error) {
	base := filepath.Base(name)
	m := nameRe.FindStringSubmatch(base)
	if m == nil {
		return nil, &ParseError{Name: base, Reason: "filename does not match edition_author_work.ext convention"}
	}
	return &Parsed{
		Edition:    m[1],
		Author:     m[2],
		WorkNumber: normalizeWork(m[3]),
		Ext:        strings.ToLower(m[4]),
		Raw:        base,
	}, nil
}

// normalizeWork strips leading zeros so that "001" and "1" compare equal.
func normalizeWork(w string) string {
	s := strings.TrimLeft(w, "0")
	if s == "" {
		return "0"
	}
	return s
}

// Key returns a stable composite key for matching files against the manifest.
func Key(p *Parsed) string {
	if p == nil {
		return ""
	}
	return p.Edition + "\x00" + p.Author + "\x00" + p.WorkNumber
}

// ParseError describes a filename that could not be parsed.
type ParseError struct {
	Name   string
	Reason string
}

func (e *ParseError) Error() string {
	return "parse " + e.Name + ": " + e.Reason
}

// IsParseError reports whether err is a *ParseError.
func IsParseError(err error) bool {
	var pe *ParseError
	return errors.As(err, &pe)
}
