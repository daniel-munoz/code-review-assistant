package orchestrator

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// logFiles makes a parser log each file, if the log has that level.
func (o *Orchestrator) logFiles(inner parser.Parser) parser.Parser {
	if !o.log.Enabled(slog.LevelDebug) {
		return inner
	}
	return &loggingParser{inner: inner, log: o.log, workers: o.config.Analysis.Workers}
}

type loggingParser struct {
	inner   parser.Parser
	log     *logging.Logger
	workers int
}

// ParseFile implements parser.Parser.
func (p *loggingParser) ParseFile(path string) (*parser.FileMetrics, error) {
	start := time.Now()
	metrics, err := p.inner.ParseFile(path)
	took := time.Since(start)
	if err != nil { // Without the error, which can quote the code
		p.log.Debug("parse", "not parsed", "file", path, "duration", took)
	} else {
		p.log.Debug("parse", "parsed", "file", path, "duration", took)
	}
	return metrics, err
}

// ParseDirectory implements parser.Parser.
func (p *loggingParser) ParseDirectory(rootPath string, excludePatterns []string, extensions []string, statusReporter status.Reporter) ([]*parser.FileMetrics, []error) {
	return parser.ParseTree(p, rootPath, parser.FileFilter{Exclude: excludePatterns, Extensions: extensions}, p.workers, statusReporter)
}

// logExcluded logs which files and directories the exclude patterns leave out.
// It looks for them itself, since only the most detailed log needs them.
func (o *Orchestrator) logExcluded(dir sourceDir) {
	if !o.log.Enabled(logging.LevelTrace) {
		return
	}
	parser.FindFiles(dir.path, parser.FileFilter{
		Exclude: dir.exclude, Extensions: o.lang.Extensions(),
		Excluded: func(path string) { o.log.Trace("parse", "excluded", "path", path) },
	})
}

// logDetectors makes the detectors log each file and measure their time, as far
// as the log has those levels.
func (o *Orchestrator) logDetectors(inner language.DetectorRunner) language.DetectorRunner {
	if timed, ok := inner.(language.TimedDetectors); ok && o.log.Enabled(slog.LevelDebug) {
		o.timings = &detectors.Timings{}
		timed.SetTimings(o.timings)
	}
	if inner == nil || !o.log.Enabled(logging.LevelTrace) {
		return inner
	}
	return &loggingDetectors{inner: inner, log: o.log}
}

type loggingDetectors struct {
	inner language.DetectorRunner
	log   *logging.Logger
}

// RunDetectors implements language.DetectorRunner.
func (d *loggingDetectors) RunDetectors(cfg *config.AnalysisConfig, file *parser.FileMetrics) []*detectors.Issue {
	start := time.Now()
	issues := d.inner.RunDetectors(cfg, file)
	d.log.Trace("detectors", "checked", "file", file.FilePath, "duration", time.Since(start), "issues", len(issues))
	return issues
}

// analyze runs the analyzer, and logs the time of each detector.
func (o *Orchestrator) analyze(targetPath string, files []*parser.FileMetrics) (*analyzer.AnalysisResult, error) {
	result, err := o.analyzer.Analyze(o.projectDir(targetPath), files)
	for _, timing := range o.timings.Take() {
		o.log.Debug("detectors", "detector", "name", timing.Name, "duration", timing.Duration, "calls", timing.Calls, "issues", timing.Issues)
	}
	return result, err
}

// logSetup logs what the run is going to do.
func (o *Orchestrator) logSetup(targetPath string) {
	kind := partialRun(o.config)
	if kind == "" {
		kind = "full"
	}
	cfg := &o.config.Analysis
	o.log.Debug("setup", "run", "target", targetPath, "kind", kind, "format", o.config.Output.Format, "workers", cfg.Workers, "coverage", cfg.EnableCoverage)
	for _, run := range o.allRuns() {
		run.log.Debug("setup", "language", "language", run.lang.Name(), "detected", isAuto(o.config.Language), "dir", run.projectDir(targetPath))
	}
}

// writeReport writes the report. comparison is nil if there is none.
func (o *Orchestrator) writeReport(result *analyzer.AnalysisResult, compared *comparison.ComparisonResult) error {
	defer o.log.Phase("report")()
	if err := o.reporter.Report(result, compared); err != nil {
		return fmt.Errorf("failed to generate report: %w", err)
	}
	return nil
}
