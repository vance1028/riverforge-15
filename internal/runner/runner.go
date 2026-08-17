// Package runner orchestrates the scan, classify, archive and report flow.
package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"museum-archivist/internal/archiver"
	"museum-archivist/internal/audit"
	"museum-archivist/internal/config"
	"museum-archivist/internal/inventory"
	"museum-archivist/internal/manifest"
	"museum-archivist/internal/parser"
	"museum-archivist/internal/state"
)

// Outcome is the disposition of a file in the report.
type Outcome string

const (
	OutcomeArchived Outcome = "archived"
	OutcomePlanned  Outcome = "planned"
	OutcomeSkipped  Outcome = "skipped"
	OutcomeAnomaly  Outcome = "anomaly"
)

// Error type classifications used for retry-by-error-type.
const (
	ErrParse      = "ParseError"
	ErrFormat     = "FormatError"
	ErrResolution = "ResolutionError"
	ErrConflict   = "ConflictError"
	ErrIO         = "IOError"
	ErrUnowned    = "UnownedError"
	ErrDuplicate  = "DuplicateError"
	ErrProbe      = "ProbeError"
)

// FileRecord is a per-file entry in the report.
type FileRecord struct {
	Source     string  `json:"source"`
	Name       string  `json:"name"`
	Dest       string  `json:"dest,omitempty"`
	Outcome    Outcome `json:"outcome"`
	Class      string  `json:"class"`
	Reason     string  `json:"reason,omitempty"`
	Edition    string  `json:"edition,omitempty"`
	Author     string  `json:"author,omitempty"`
	WorkNumber string  `json:"work_number,omitempty"`
}

// MissingRecord is a manifest entry with no usable file.
type MissingRecord struct {
	Edition    string `json:"edition"`
	Author     string `json:"author"`
	WorkNumber string `json:"work_number"`
	Title      string `json:"title,omitempty"`
	MemberID   string `json:"member_id,omitempty"`
}

// Summary aggregates run counts.
type Summary struct {
	TotalScanned int `json:"total_scanned"`
	Processed    int `json:"processed"`
	Skipped      int `json:"skipped"`
	Anomalies    int `json:"anomalies"`
	Missing      int `json:"missing"`
	Duplicates   int `json:"duplicates"`
	Unowned      int `json:"unowned"`
}

// Report is the structured output of a run.
type Report struct {
	GeneratedAt time.Time       `json:"generated_at"`
	Mode        string          `json:"mode"`
	SourceDir   string          `json:"source_dir"`
	OutputDir   string          `json:"output_dir"`
	Summary     Summary         `json:"summary"`
	Processed   []FileRecord    `json:"processed"`
	Skipped     []FileRecord    `json:"skipped"`
	Anomalies   []FileRecord    `json:"anomalies"`
	Missing     []MissingRecord `json:"missing"`
}

// RollbackReport records the outcome of a rollback operation.
type RollbackReport struct {
	Removed []string          `json:"removed"`
	Missing []string          `json:"missing"`
	Failed  map[string]string `json:"failed"`
}

// Runner ties together inventory, manifest, archiver, state and audit.
type Runner struct {
	cfg   *config.Config
	man   *manifest.Manifest
	arch  *archiver.Archiver
	st    *state.State
	audit *audit.Logger
}

// New constructs a Runner from its dependencies.
func New(cfg *config.Config, man *manifest.Manifest, arch *archiver.Archiver, st *state.State, log *audit.Logger) *Runner {
	return &Runner{cfg: cfg, man: man, arch: arch, st: st, audit: log}
}

type candidate struct {
	item inventory.FileItem
	p    *parser.Parsed
}

// Run executes the full classify/archive flow and returns a report.
func (r *Runner) Run(ctx context.Context) (*Report, error) {
	inv, err := inventory.Scan(r.cfg.SourceDir)
	if err != nil {
		return nil, fmt.Errorf("scan source: %w", err)
	}
	r.log("scan", r.cfg.SourceDir, "ok", fmt.Sprintf("%d files", len(inv.Items)))

	manifestMatched := map[string]bool{}
	archivableByKey := map[string][]candidate{}
	var processed, skipped, anomalies []FileRecord
	retrySet := r.cfg.RetrySet()

	for _, item := range inv.Items {
		if r.st.IsProcessed(item.Path) {
			skipped = append(skipped, mkRec(item, OutcomeSkipped, "AlreadyProcessed", "already archived in a previous run"))
			continue
		}
		if rec, gate := r.retryGate(item, retrySet); gate {
			skipped = append(skipped, rec)
			continue
		}
		if !r.cfg.FormatAllowed(item.Ext) {
			skipped = append(skipped, mkRec(item, OutcomeSkipped, ErrFormat, fmt.Sprintf("format %q not in allowed list", item.Ext)))
			continue
		}
		p, perr := parser.Parse(item.Name)
		if perr != nil {
			anomalies = append(anomalies, withParse(item, OutcomeAnomaly, ErrParse, perr.Error(), nil))
			r.recordFailure(item.Path, ErrParse, perr.Error())
			continue
		}
		if _, ok := r.man.Lookup(p.Edition, p.Author, p.WorkNumber); !ok {
			anomalies = append(anomalies, withParse(item, OutcomeAnomaly, ErrUnowned, "no manifest entry for this work", p))
			r.recordFailure(item.Path, ErrUnowned, "no manifest entry")
			continue
		}
		manifestMatched[manifest.Key(p.Edition, p.Author, p.WorkNumber)] = true
		if item.ProbeErr != "" {
			anomalies = append(anomalies, withParse(item, OutcomeAnomaly, ErrProbe, item.ProbeErr, p))
			r.recordFailure(item.Path, ErrProbe, item.ProbeErr)
			continue
		}
		if reason := r.resolutionReason(item); reason != "" {
			skipped = append(skipped, withParse(item, OutcomeSkipped, ErrResolution, reason, p))
			continue
		}
		key := parser.Key(p)
		archivableByKey[key] = append(archivableByKey[key], candidate{item: item, p: p})
	}

	for _, group := range archivableByKey {
		if len(group) > 1 {
			reason := fmt.Sprintf("%d archivable files share the same work key", len(group))
			for _, c := range group {
				anomalies = append(anomalies, withParse(c.item, OutcomeAnomaly, ErrDuplicate, reason, c.p))
				r.recordFailure(c.item.Path, ErrDuplicate, reason)
				r.log("archive", c.item.Path, "duplicate", reason)
			}
			continue
		}
	}

	for _, rec := range r.archiveAll(ctx, collectCands(archivableByKey)) {
		switch rec.Outcome {
		case OutcomeArchived, OutcomePlanned:
			processed = append(processed, rec)
		case OutcomeSkipped:
			skipped = append(skipped, rec)
		default:
			anomalies = append(anomalies, rec)
		}
	}

	var missing []MissingRecord
	for _, e := range r.man.Entries() {
		if !manifestMatched[manifest.Key(e.Edition, e.Author, e.WorkNumber)] {
			missing = append(missing, MissingRecord{Edition: e.Edition, Author: e.Author, WorkNumber: e.WorkNumber, Title: e.Title, MemberID: e.MemberID})
		}
	}

	sortRecords(processed)
	sortRecords(skipped)
	sortRecords(anomalies)
	sort.Slice(missing, func(i, j int) bool {
		a, b := missing[i], missing[j]
		if a.Edition != b.Edition {
			return a.Edition < b.Edition
		}
		if a.Author != b.Author {
			return a.Author < b.Author
		}
		return a.WorkNumber < b.WorkNumber
	})

	rep := &Report{
		GeneratedAt: time.Now().UTC(),
		Mode:        r.mode(),
		SourceDir:   r.cfg.SourceDir,
		OutputDir:   r.cfg.OutputDir,
		Summary: Summary{
			TotalScanned: len(inv.Items),
			Processed:    len(processed),
			Skipped:      len(skipped),
			Anomalies:    len(anomalies),
			Missing:      len(missing),
			Duplicates:   countClass(anomalies, ErrDuplicate),
			Unowned:      countClass(anomalies, ErrUnowned),
		},
		Processed: processed,
		Skipped:   skipped,
		Anomalies: anomalies,
		Missing:   missing,
	}

	if !r.cfg.DryRun {
		if err := r.st.Save(); err != nil {
			r.log("state", r.cfg.StatePath, "failed", err.Error())
		}
	}
	r.log("run", r.cfg.SourceDir, r.mode(), fmt.Sprintf("processed=%d skipped=%d anomalies=%d missing=%d",
		rep.Summary.Processed, rep.Summary.Skipped, rep.Summary.Anomalies, rep.Summary.Missing))
	return rep, nil
}

func collectCands(byKey map[string][]candidate) []candidate {
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []candidate
	for _, k := range keys {
		if len(byKey[k]) == 1 {
			out = append(out, byKey[k][0])
		}
	}
	return out
}

func (r *Runner) archiveAll(ctx context.Context, cands []candidate) []FileRecord {
	results := make([]FileRecord, 0, len(cands))
	if len(cands) == 0 {
		return results
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan candidate, len(cands))
	for _, c := range cands {
		jobs <- c
	}
	close(jobs)
	workers := r.cfg.Concurrency
	if workers < 1 {
		workers = 1
	}
	if workers > len(cands) {
		workers = len(cands)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range jobs {
				rec := r.archiveOne(ctx, c)
				mu.Lock()
				results = append(results, rec)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return results
}

func (r *Runner) archiveOne(ctx context.Context, c candidate) FileRecord {
	item, p := c.item, c.p
	rec := withParse(item, "", "", "", p)
	rel, err := r.arch.Dest(archiver.ParsedInput{Edition: p.Edition, Author: p.Author, WorkNumber: p.WorkNumber, Ext: p.Ext})
	if err != nil {
		rec.Outcome = OutcomeAnomaly
		rec.Class = ErrIO
		rec.Reason = err.Error()
		r.recordFailure(item.Path, ErrIO, err.Error())
		return rec
	}
	dest := filepath.Join(r.cfg.OutputDir, rel)
	rec.Dest = dest
	if r.cfg.DryRun {
		if _, statErr := os.Stat(dest); statErr == nil && !r.cfg.Overwrite {
			rec.Outcome = OutcomeAnomaly
			rec.Class = ErrConflict
			rec.Reason = "destination already exists"
			r.recordFailure(item.Path, ErrConflict, rec.Reason)
			return rec
		}
		rec.Outcome = OutcomePlanned
		rec.Class = "Planned"
		r.log("plan", item.Path, "ok", "dest="+dest)
		return rec
	}
	if err := ctx.Err(); err != nil {
		rec.Outcome = OutcomeSkipped
		rec.Class = "Canceled"
		rec.Reason = err.Error()
		return rec
	}
	res, err := r.arch.Archive(item.Path, dest)
	if err != nil {
		et := ErrIO
		if archiver.IsConflict(err) {
			et = ErrConflict
		}
		rec.Outcome = OutcomeAnomaly
		rec.Class = et
		rec.Reason = err.Error()
		r.recordFailure(item.Path, et, err.Error())
		r.log("archive", item.Path, "failed", err.Error())
		return rec
	}
	rec.Outcome = OutcomeArchived
	rec.Class = "Archived"
	r.st.MarkDone(item.Path, res.Dest, item.Checksum)
	r.log("archive", item.Path, "ok", "dest="+res.Dest)
	return rec
}

// Rollback removes all archived destinations recorded in state.
func (r *Runner) Rollback(ctx context.Context) (*RollbackReport, error) {
	mappings := r.st.Mappings()
	ams := make([]archiver.Mapping, 0, len(mappings))
	for _, m := range mappings {
		ams = append(ams, archiver.Mapping{Source: m.Source, Dest: m.Dest})
	}
	res := r.arch.Rollback(ams)
	for _, d := range res.Removed {
		r.log("rollback", d, "ok", "removed")
	}
	for _, d := range res.Missing {
		r.log("rollback", d, "missing", "not found")
	}
	for d, e := range res.Failed {
		r.log("rollback", d, "failed", e.Error())
	}
	for _, m := range mappings {
		r.st.Forget(m.Source)
	}
	if err := r.st.Save(); err != nil {
		return nil, err
	}
	rep := &RollbackReport{
		Removed: res.Removed,
		Missing: res.Missing,
		Failed:  make(map[string]string, len(res.Failed)),
	}
	for d, e := range res.Failed {
		rep.Failed[d] = e.Error()
	}
	return rep, nil
}

// WriteReport writes a JSON report to path atomically.
func WriteReport(path string, rep *Report) error {
	if path == "" {
		return nil
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create report dir: %w", err)
		}
	}
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal report: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename report: %w", err)
	}
	return nil
}

func (r *Runner) mode() string {
	if r.cfg.DryRun {
		return "dry-run"
	}
	return "commit"
}

func (r *Runner) log(action, subject, status, reason string) {
	if r.audit == nil {
		return
	}
	_ = r.audit.Log(action, subject, status, reason)
}

func (r *Runner) recordFailure(source, et, msg string) {
	if r.cfg.DryRun {
		return
	}
	r.st.MarkFailed(source, et, msg)
}

func (r *Runner) retryGate(item inventory.FileItem, retrySet map[string]bool) (FileRecord, bool) {
	if len(retrySet) == 0 {
		return FileRecord{}, false
	}
	rec, ok := r.st.Get(item.Path)
	if !ok || rec.Status != state.StatusFailed {
		return FileRecord{}, false
	}
	if retrySet[rec.ErrorType] {
		return FileRecord{}, false
	}
	return mkRec(item, OutcomeSkipped, "PendingRetry",
		fmt.Sprintf("previously failed (%s); not selected for retry", rec.ErrorType)), true
}

func (r *Runner) resolutionReason(item inventory.FileItem) string {
	if r.cfg.MinWidth > 0 && item.Width < r.cfg.MinWidth {
		return fmt.Sprintf("width %d below minimum %d", item.Width, r.cfg.MinWidth)
	}
	if r.cfg.MinHeight > 0 && item.Height < r.cfg.MinHeight {
		return fmt.Sprintf("height %d below minimum %d", item.Height, r.cfg.MinHeight)
	}
	return ""
}

func mkRec(item inventory.FileItem, outcome Outcome, class, reason string) FileRecord {
	return FileRecord{Source: item.Path, Name: item.Name, Outcome: outcome, Class: class, Reason: reason}
}

func withParse(item inventory.FileItem, outcome Outcome, class, reason string, p *parser.Parsed) FileRecord {
	rec := mkRec(item, outcome, class, reason)
	if p != nil {
		rec.Edition, rec.Author, rec.WorkNumber = p.Edition, p.Author, p.WorkNumber
	}
	return rec
}

func sortRecords(recs []FileRecord) {
	sort.Slice(recs, func(i, j int) bool { return recs[i].Source < recs[j].Source })
}

func countClass(recs []FileRecord, class string) int {
	n := 0
	for _, r := range recs {
		if r.Class == class {
			n++
		}
	}
	return n
}
