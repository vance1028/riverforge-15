package runner

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"museum-archivist/internal/archiver"
	"museum-archivist/internal/audit"
	"museum-archivist/internal/config"
	"museum-archivist/internal/manifest"
	"museum-archivist/internal/state"
)

func writePNGFile(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.Black)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func writeJPEGFile(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.Black)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, nil); err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	src, out, statePath, auditPath, manifestPath, reportPath string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	base := t.TempDir()
	fx := &fixture{
		src:          filepath.Join(base, "src"),
		out:          filepath.Join(base, "out"),
		statePath:    filepath.Join(base, "st", "state.json"),
		auditPath:    filepath.Join(base, "st", "audit.jsonl"),
		manifestPath: filepath.Join(base, "manifest.csv"),
		reportPath:   filepath.Join(base, "report.json"),
	}
	if err := os.MkdirAll(fx.src, 0o755); err != nil {
		t.Fatal(err)
	}
	return fx
}

func (fx *fixture) writeManifest(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(fx.manifestPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (fx *fixture) config(dryRun bool) *config.Config {
	return &config.Config{
		SourceDir:      fx.src,
		OutputDir:      fx.out,
		ManifestPath:   fx.manifestPath,
		NamingTemplate: "{{.Edition}}/{{.Author}}/{{.WorkNumber}}.{{.Ext}}",
		AllowedFormats: []string{"png", "jpg"},
		MinWidth:       2,
		MinHeight:      2,
		Overwrite:      false,
		ReportPath:     fx.reportPath,
		StatePath:      fx.statePath,
		AuditLogPath:   fx.auditPath,
		DryRun:         dryRun,
		Concurrency:    2,
	}
}

func (fx *fixture) runner(t *testing.T, cfg *config.Config) *Runner {
	t.Helper()
	st, err := state.Load(cfg.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	man, err := manifest.Load(cfg.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	arch, err := archiver.New(cfg.NamingTemplate, cfg.Overwrite)
	if err != nil {
		t.Fatal(err)
	}
	log, err := audit.Open(cfg.AuditLogPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	return New(cfg, man, arch, st, log)
}

func TestDryRunPlans(t *testing.T) {
	fx := newFixture(t)
	fx.writeManifest(t, "edition,author,work_number,member_id,title\n5,张三,1,M1,T1\n5,张三,2,M1,T2\n")
	writePNGFile(t, filepath.Join(fx.src, "5_张三_001.png"), 4, 4)
	writePNGFile(t, filepath.Join(fx.src, "5_张三_002.png"), 4, 4)
	cfg := fx.config(true)
	r := fx.runner(t, cfg)
	rep, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Mode != "dry-run" {
		t.Errorf("mode: got %q", rep.Mode)
	}
	if rep.Summary.Processed != 2 {
		t.Fatalf("processed: got %d want 2", rep.Summary.Processed)
	}
	for _, p := range rep.Processed {
		if p.Outcome != OutcomePlanned {
			t.Errorf("outcome: got %q want planned", p.Outcome)
		}
		if p.Dest == "" {
			t.Error("planned dest should be populated")
		}
	}
	if entries, _ := os.ReadDir(fx.out); len(entries) != 0 {
		t.Errorf("dry-run should not write files: got %d", len(entries))
	}
	st, _ := state.Load(cfg.StatePath)
	if st.IsProcessed(filepath.Join(fx.src, "5_张三_001.png")) {
		t.Error("dry-run should not mark state done")
	}
}

func TestCommitAndIdempotent(t *testing.T) {
	fx := newFixture(t)
	fx.writeManifest(t, "edition,author,work_number,member_id,title\n5,张三,1,M1,T1\n")
	src := filepath.Join(fx.src, "5_张三_001.png")
	writePNGFile(t, src, 4, 4)
	cfg := fx.config(false)
	r := fx.runner(t, cfg)
	rep, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Processed != 1 || rep.Processed[0].Outcome != OutcomeArchived {
		t.Fatalf("expected 1 archived, got %+v", rep.Summary)
	}
	dst := filepath.Join(fx.out, "5", "张三", "1.png")
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("dest not created: %v", err)
	}
	if err := WriteReport(cfg.ReportPath, rep); err != nil {
		t.Fatal(err)
	}

	// second run must be idempotent
	st2, _ := state.Load(cfg.StatePath)
	r2 := fx.runner(t, cfg)
	_ = st2
	rep2, err := r2.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Summary.Skipped != 1 {
		t.Errorf("expected 1 skipped on rerun, got %d", rep2.Summary.Skipped)
	}
	if rep2.Summary.Processed != 0 {
		t.Errorf("expected 0 processed on rerun, got %d", rep2.Summary.Processed)
	}
}

func TestDuplicateAnomaly(t *testing.T) {
	fx := newFixture(t)
	fx.writeManifest(t, "edition,author,work_number,member_id,title\n5,张三,1,M1,T1\n")
	writePNGFile(t, filepath.Join(fx.src, "5_张三_001.png"), 4, 4)
	writePNGFile(t, filepath.Join(fx.src, "5-张三-001.png"), 4, 4)
	cfg := fx.config(false)
	r := fx.runner(t, cfg)
	rep, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Duplicates != 2 {
		t.Errorf("duplicates: got %d want 2", rep.Summary.Duplicates)
	}
	if rep.Summary.Processed != 0 {
		t.Errorf("should not archive duplicates, processed=%d", rep.Summary.Processed)
	}
	dst := filepath.Join(fx.out, "5", "张三", "1.png")
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Error("no file should be archived for duplicates")
	}
}

func TestMissingAndUnowned(t *testing.T) {
	fx := newFixture(t)
	fx.writeManifest(t, "edition,author,work_number,member_id,title\n5,张三,1,M1,T1\n6,李四,1,M2,T2\n")
	writePNGFile(t, filepath.Join(fx.src, "9_王五_001.png"), 4, 4)
	cfg := fx.config(false)
	r := fx.runner(t, cfg)
	rep, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Unowned != 1 {
		t.Errorf("unowned: got %d want 1", rep.Summary.Unowned)
	}
	if rep.Summary.Missing != 2 {
		t.Errorf("missing: got %d want 2", rep.Summary.Missing)
	}
	if rep.Summary.Processed != 0 {
		t.Errorf("processed: got %d want 0", rep.Summary.Processed)
	}
}

func TestFormatResolutionSkip(t *testing.T) {
	fx := newFixture(t)
	fx.writeManifest(t, "edition,author,work_number,member_id,title\n5,张三,1,M1,T1\n5,张三,2,M1,T2\n5,张三,3,M1,T3\n")
	writeJPEGFile(t, filepath.Join(fx.src, "5_张三_001.jpg"), 4, 4)
	writePNGFile(t, filepath.Join(fx.src, "5_张三_002.png"), 1, 1)
	writePNGFile(t, filepath.Join(fx.src, "5_张三_003.png"), 4, 4)
	cfg := fx.config(false)
	cfg.AllowedFormats = []string{"png"}
	r := fx.runner(t, cfg)
	rep, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Processed != 1 {
		t.Errorf("processed: got %d want 1", rep.Summary.Processed)
	}
	if rep.Summary.Skipped != 2 {
		t.Errorf("skipped: got %d want 2", rep.Summary.Skipped)
	}
	classes := map[string]int{}
	for _, s := range rep.Skipped {
		classes[s.Class]++
	}
	if classes[ErrFormat] != 1 {
		t.Errorf("format skips: got %d want 1", classes[ErrFormat])
	}
	if classes[ErrResolution] != 1 {
		t.Errorf("resolution skips: got %d want 1", classes[ErrResolution])
	}
}

func TestRetryByErrorType(t *testing.T) {
	fx := newFixture(t)
	fx.writeManifest(t, "edition,author,work_number,member_id,title\n5,张三,1,M1,T1\n")
	src := filepath.Join(fx.src, "badname.png")
	writePNGFile(t, src, 4, 4)
	cfg := fx.config(false)

	// run 1: records ParseError, attempts becomes 1
	r1 := fx.runner(t, cfg)
	if _, err := r1.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	st, _ := state.Load(cfg.StatePath)
	rec, ok := st.Get(src)
	if !ok || rec.Status != state.StatusFailed || rec.ErrorType != ErrParse {
		t.Fatalf("run1 state wrong: %+v", rec)
	}
	attempts1 := rec.Attempts

	// run 2: retry only IOError -> file skipped as PendingRetry, attempts unchanged
	cfg2 := fx.config(false)
	cfg2.RetryErrors = []string{"IOError"}
	r2 := fx.runner(t, cfg2)
	rep2, err := r2.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range rep2.Skipped {
		if s.Class == "PendingRetry" {
			found = true
		}
	}
	if !found {
		t.Error("expected PendingRetry skip when error type not in retry set")
	}
	st2, _ := state.Load(cfg.StatePath)
	rec2, _ := st2.Get(src)
	if rec2.Attempts != attempts1 {
		t.Errorf("attempts should not change: got %d want %d", rec2.Attempts, attempts1)
	}

	// run 3: retry ParseError -> reprocessed, attempts increments
	cfg3 := fx.config(false)
	cfg3.RetryErrors = []string{ErrParse}
	r3 := fx.runner(t, cfg3)
	if _, err := r3.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	st3, _ := state.Load(cfg.StatePath)
	rec3, _ := st3.Get(src)
	if rec3.Attempts != attempts1+1 {
		t.Errorf("attempts should increment: got %d want %d", rec3.Attempts, attempts1+1)
	}
}

func TestContextCancel(t *testing.T) {
	fx := newFixture(t)
	var mb bytes.Buffer
	mb.WriteString("edition,author,work_number,member_id,title\n")
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&mb, "5,张三,%d,M,T\n", i)
	}
	fx.writeManifest(t, mb.String())
	for i := 1; i <= 10; i++ {
		writePNGFile(t, filepath.Join(fx.src, fmt.Sprintf("5_张三_%03d.png", i)), 4, 4)
	}
	cfg := fx.config(false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := fx.runner(t, cfg)
	rep, err := r.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Processed != 0 {
		t.Errorf("expected 0 processed under cancellation, got %d", rep.Summary.Processed)
	}
	canceled := 0
	for _, s := range rep.Skipped {
		if s.Class == "Canceled" {
			canceled++
		}
	}
	if canceled != 10 {
		t.Errorf("canceled: got %d want 10", canceled)
	}
}

func TestRollbackFlow(t *testing.T) {
	fx := newFixture(t)
	fx.writeManifest(t, "edition,author,work_number,member_id,title\n5,张三,1,M1,T1\n")
	src := filepath.Join(fx.src, "5_张三_001.png")
	writePNGFile(t, src, 4, 4)
	cfg := fx.config(false)
	r := fx.runner(t, cfg)
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(fx.out, "5", "张三", "1.png")
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("dest not created: %v", err)
	}

	st, _ := state.Load(cfg.StatePath)
	arch, _ := archiver.New(cfg.NamingTemplate, cfg.Overwrite)
	log, err := audit.Open(cfg.AuditLogPath)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	r2 := New(cfg, nil, arch, st, log)
	rep, err := r2.Rollback(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Removed) != 1 {
		t.Fatalf("removed: got %d want 1", len(rep.Removed))
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Error("archived destination should be removed by rollback")
	}
	if _, err := os.Stat(src); err != nil {
		t.Error("original source file should be preserved")
	}
	st2, _ := state.Load(cfg.StatePath)
	if st2.IsProcessed(src) {
		t.Error("state should be cleared after rollback")
	}
}
