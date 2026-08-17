// Command archivist organizes mixed exhibition collections into a normalized archive.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"museum-archivist/internal/archiver"
	"museum-archivist/internal/audit"
	"museum-archivist/internal/config"
	"museum-archivist/internal/manifest"
	"museum-archivist/internal/runner"
	"museum-archivist/internal/state"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "config.json", "path to JSON config file")
	commit := flag.Bool("commit", false, "archive files to disk (default is a dry-run preview)")
	retry := flag.String("retry", "", "comma-separated error types to retry (e.g. ParseError,IOError)")
	doRollback := flag.Bool("rollback", false, "remove archived files using state mappings and exit")
	report := flag.String("report", "", "override report output path")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	if *report != "" {
		cfg.ReportPath = *report
	}
	if *retry != "" {
		cfg.RetryErrors = splitCSV(*retry)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *doRollback {
		return rollbackRun(ctx, cfg)
	}
	cfg.DryRun = !*commit
	return archiveRun(ctx, cfg)
}

func archiveRun(ctx context.Context, cfg *config.Config) error {
	log, err := audit.Open(cfg.AuditLogPath)
	if err != nil {
		return fmt.Errorf("open audit log: %w", err)
	}
	defer log.Close()

	st, err := state.Load(cfg.StatePath)
	if err != nil {
		return fmt.Errorf("load state: %w", err)
	}
	man, err := manifest.Load(cfg.ManifestPath)
	if err != nil {
		return fmt.Errorf("load manifest: %w", err)
	}
	arch, err := archiver.New(cfg.NamingTemplate, cfg.Overwrite)
	if err != nil {
		return err
	}
	r := runner.New(cfg, man, arch, st, log)
	rep, err := r.Run(ctx)
	if err != nil {
		return err
	}
	if err := runner.WriteReport(cfg.ReportPath, rep); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	printSummary(rep)
	return nil
}

func rollbackRun(ctx context.Context, cfg *config.Config) error {
	log, err := audit.Open(cfg.AuditLogPath)
	if err != nil {
		return fmt.Errorf("open audit log: %w", err)
	}
	defer log.Close()

	st, err := state.Load(cfg.StatePath)
	if err != nil {
		return fmt.Errorf("load state: %w", err)
	}
	arch, err := archiver.New(cfg.NamingTemplate, cfg.Overwrite)
	if err != nil {
		return err
	}
	r := runner.New(cfg, nil, arch, st, log)
	rep, err := r.Rollback(ctx)
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(data))
	return nil
}

func printSummary(rep *runner.Report) {
	fmt.Printf("mode=%s scanned=%d processed=%d skipped=%d anomalies=%d missing=%d duplicates=%d unowned=%d\n",
		rep.Mode, rep.Summary.TotalScanned, rep.Summary.Processed, rep.Summary.Skipped,
		rep.Summary.Anomalies, rep.Summary.Missing, rep.Summary.Duplicates, rep.Summary.Unowned)
	fmt.Printf("report written: %d processed, %d skipped, %d anomalies, %d missing\n",
		len(rep.Processed), len(rep.Skipped), len(rep.Anomalies), len(rep.Missing))
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
