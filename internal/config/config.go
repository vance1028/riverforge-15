// Package config defines the runtime configuration for the archive tool.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Config holds all parameters that drive an archive run.
type Config struct {
	SourceDir      string   `json:"source_dir"`
	OutputDir      string   `json:"output_dir"`
	ManifestPath   string   `json:"manifest_path"`
	NamingTemplate string   `json:"naming_template"`
	AllowedFormats []string `json:"allowed_formats"`
	MinWidth       int      `json:"min_width"`
	MinHeight      int      `json:"min_height"`
	Overwrite      bool     `json:"overwrite"`
	ReportPath     string   `json:"report_path"`
	StatePath      string   `json:"state_path"`
	AuditLogPath   string   `json:"audit_log_path"`
	DryRun         bool     `json:"dry_run"`
	Concurrency    int      `json:"concurrency"`
	RetryErrors    []string `json:"retry_errors"`
}

// Load reads and validates a JSON configuration file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate checks required fields and applies sensible defaults.
func (c *Config) Validate() error {
	if c.SourceDir == "" {
		return fmt.Errorf("config: source_dir is required")
	}
	if c.NamingTemplate == "" {
		return fmt.Errorf("config: naming_template is required")
	}
	if c.ReportPath == "" {
		return fmt.Errorf("config: report_path is required")
	}
	if len(c.AllowedFormats) == 0 {
		return fmt.Errorf("config: allowed_formats is required")
	}
	if c.Concurrency <= 0 {
		c.Concurrency = 4
	}
	return nil
}

// FormatAllowed reports whether the given file extension is permitted.
func (c *Config) FormatAllowed(ext string) bool {
	ext = strings.ToLower(strings.TrimSpace(ext))
	for _, f := range c.AllowedFormats {
		if strings.ToLower(strings.TrimSpace(f)) == ext {
			return true
		}
	}
	return false
}

// RetrySet returns the configured retry error types as a set lookup.
func (c *Config) RetrySet() map[string]bool {
	set := make(map[string]bool, len(c.RetryErrors))
	for _, e := range c.RetryErrors {
		if e = strings.TrimSpace(e); e != "" {
			set[e] = true
		}
	}
	return set
}
