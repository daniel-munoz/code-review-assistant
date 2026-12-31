package orchestrator

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/golang"     // Register Go language
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/java"       // Register Java language
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/javascript" // Register JavaScript/TypeScript language
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/kotlin"     // Register Kotlin language
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/python"     // Register Python language
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/monorepo"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/daniel-munoz/code-review-assistant/internal/reporter"
	"github.com/daniel-munoz/code-review-assistant/internal/rules"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
)

// Orchestrator coordinates the complete code analysis pipeline.
//
// The orchestrator implements the analysis workflow:
//  1. Load: Load previous report for comparison (if enabled)
//  2. Parse: Discover and parse all source files for the detected language
//  3. Analyze: Apply metrics and quality checks
//  4. Compare: Compare with previous report (if enabled)
//  5. Report: Format and output results (including comparison)
//  6. Save: Store report for historical tracking (if enabled)
//
// Each stage is delegated to specialized components (Parser, Analyzer, Reporter,
// Storage, Comparator) that are configured and initialized based on the provided Config.
type Orchestrator struct {
	config     *config.Config
	lang       language.Language // Language provider
	parser     parser.Parser
	analyzer   analyzer.Analyzer
	reporter   reporter.Reporter
	storage    storage.Storage        // Phase 3: Persistent storage (optional)
	comparator *comparison.Comparator // Phase 3: Historical comparison (optional)
	status     status.Reporter        // Live status reporting
	log        *logging.Logger        // Debug log; nil if it is off
	timings    *detectors.Timings     // Of the detectors; nil unless the log has them

	stderr      io.Writer                // Warnings and notes (stdout carries only the report)
	fullMetrics []*parser.FileMetrics    // Diff mode with --with-deps: whole-project metrics for dependency analysis
	history     *git.History             // What churn is measured from; nil without churn
	parseErrors []error                  // Of the files that were left out
	ignore      *ignore.List             // What not to report; nil with --no-ignore
	result      *analyzer.AnalysisResult // Result of the last successful analysis, for exit-code decisions

	metrics []analyzer.Metric // From the configuration, those that are on
	layout  *monorepo.Layout  // With --project: the projects of the repository
	project *monorepo.Project // The one that this run is over; nil for all of them, or without --project
	dirs    []sourceDir       // The directories of the project and what it shares; nil without a project

	runs         []*Orchestrator // Over several languages or projects: one for each, in place of lang, parser and analyzer
	label        string          // In one of runs: its name in messages
	coverageTurn *sync.Mutex     // In one of runs: held while its test suite runs

	historyHead string // When watching: the commit that history was read at
	reuse       *reuse // Shared by all runs; nil unless this is for watching

	authors *authorHistory // What author metrics are measured from
}

// New creates a new Orchestrator with the given configuration.
//
// This function initializes all pipeline components:
//   - Language: detects or uses configured language for analysis, or all of them
//   - Parser: for AST-based metrics extraction
//   - Analyzer: for applying thresholds and detecting issues
//   - Reporter: for formatted output (based on config.Output.Format)
//   - Storage: for persistent storage (if enabled in Phase 3)
//   - Comparator: for historical comparison (if enabled in Phase 3)
//
// The targetPath is used for language auto-detection when config.Language is "auto".
// Returns an error if component creation fails.
func New(cfg *config.Config, targetPath string) (*Orchestrator, error) {
	return newOrchestrator(cfg, targetPath, nil, logging.Default())
}

func newOrchestrator(cfg *config.Config, targetPath string, reuse *reuse, log *logging.Logger) (*Orchestrator, error) {
	defer log.Phase("setup")()
	partial := partialRun(cfg)
	if partial != "" {
		// Coverage is whole-project: partial runs include it only on request.
		cfg.Analysis.EnableCoverage = cfg.Analysis.Diff.WithCoverage
	}

	o := &Orchestrator{config: cfg, status: status.NewReporter(&cfg.Output), stderr: os.Stderr, reuse: reuse, log: log}
	err := o.setUpLanguages(targetPath)
	if err == nil {
		err = o.setUpMetrics()
	}
	if err == nil {
		err = o.readIgnoreList(targetPath)
	}
	if err == nil {
		err = o.setUpReporter()
	}
	if err == nil && partial == "" { // Partial runs are kept out of history
		err = o.setUpHistory()
	}
	if err != nil {
		return nil, err
	}
	o.logSetup(targetPath)
	return o, nil
}

func (o *Orchestrator) setUpReporter() error {
	r, err := reporter.NewReporter(&o.config.Output)
	if err != nil {
		return err
	}
	if htmlReporter, ok := r.(*reporter.HTMLReporter); ok {
		htmlReporter.WithComplexityLimit(o.config.Analysis.ComplexityThreshold)
	}
	o.reporter = r
	return nil
}

// setUpLanguages prepares the configured or detected language, or all of them, for
// the target or for the projects in it.
func (o *Orchestrator) setUpLanguages(targetPath string) error {
	if o.config.Project != "" {
		return o.setUpProjects(targetPath)
	}
	if o.config.Language == AllLanguages {
		return o.newLanguageRuns(targetPath)
	}
	lang, err := getLanguage(o.config, targetPath)
	if err != nil {
		if below := projectsBelow(o.config, targetPath); below != "" {
			return problem.New(problem.NoLanguage, fmt.Sprintf("%v; it has %s", err, below), "name the directory of one, or use analyze --project all to analyze each one").Because(err)
		}
		return err
	}
	return o.setUpLanguage(lang, targetPath)
}

// setUpLanguage creates the parser and the analyzer of a language, and adds its
// default exclude patterns to the configured ones.
func (o *Orchestrator) setUpLanguage(lang language.Language, targetPath string) error {
	cfg := o.config
	cfg.Analysis.ExcludePatterns = mergeExcludePatterns(cfg.Analysis.ExcludePatterns, lang.DefaultExcludePatterns())

	o.lang = lang
	o.parser = o.logFiles(lang.Parser(cfg.Analysis.Workers))
	detectorRunner, err := rules.NewRunner(lang.DetectorRunner(&cfg.Analysis), cfg.CustomRules, lang.Name(), targetPath)
	if err != nil {
		return err
	}
	detectorRunner = o.logDetectors(detectorRunner)
	if o.reuse != nil {
		o.parser = o.reuse.parser(o.parser, lang.Name(), cfg.Analysis.Workers)
		detectorRunner = o.reuse.detectors(detectorRunner, o.label)
	}
	coverageRunner := lang.CoverageRunner(&cfg.Analysis, o.status)
	if o.coverageTurn != nil {
		coverageRunner = oneAtATime(coverageRunner, o.coverageTurn, o.label)
	}
	metricsAnalyzer := analyzer.NewAnalyzer(&cfg.Analysis, o.status, detectorRunner, coverageRunner, o.depFactory())
	metricsAnalyzer.SetLog(o.log)
	if cfg.Analysis.Diff.Enabled() {
		metricsAnalyzer.SetCoverageScope(o.coverageScope(targetPath))
	}
	o.analyzer = metricsAnalyzer
	return nil
}

// partialRun names the kind of run that covers less than a full one: "diff",
// "quick", "dependency graph", or "" for a full run.
func partialRun(cfg *config.Config) string {
	kind := ""
	switch {
	case cfg.Analysis.Diff.Enabled():
		kind = "diff"
	case cfg.Analysis.Quick:
		kind = "quick"
	case cfg.Output.DepGraphFormat != "":
		kind = "dependency graph"
	}
	return kind
}

// getLanguage determines the language to use for analysis.
// If cfg.Language is "auto" or empty, it attempts to detect the language from project files.
// Otherwise, it looks up the specified language by name.
func getLanguage(cfg *config.Config, targetPath string) (language.Language, error) {
	langName := cfg.Language
	if isAuto(langName) {
		// Auto-detect from project files
		lang, err := language.DetectLanguage(targetPath)
		if err != nil {
			return nil, err
		}
		return lang, nil
	}

	lang, ok := language.Get(langName)
	if !ok {
		return nil, problem.UnknownValue("--language", langName, config.Options("language"))
	}
	return lang, nil
}

// Run executes the complete analysis pipeline on the specified directory.
//
// The pipeline workflow:
//
//  1. Load Stage (Phase 3):
//     - Load previous report for comparison (if enabled)
//
//  2. Parse Stage:
//     - Recursively discovers all .go files in targetPath
//     - Applies exclude patterns (vendor/, testdata/, etc.)
//     - Parses each file to extract metrics
//     - Reports parse errors but continues with successful files
//
//  3. Analyze Stage:
//     - Applies thresholds to detect issues
//     - Runs anti-pattern detectors
//     - Executes test coverage analysis (if enabled)
//     - Performs dependency analysis
//     - Measures code churn from the git history, and finds hotspots (if enabled)
//     - Finds duplicate code (if enabled)
//     - Calculates the custom metrics of the configuration
//
//  4. Compare Stage (Phase 3):
//     - Compare current results with previous report (if enabled)
//     - Calculate deltas and detect trends
//     - Categorize new and fixed issues
//
//  5. Report Stage:
//     - Formats results according to configured output format
//     - Includes comparison results if available
//     - Outputs to console or other configured destination
//
//  6. Save Stage (Phase 3):
//     - Save report to storage for historical tracking (if enabled)
//
// Returns an error if:
//   - No Go files are found in targetPath
//   - Analysis fails (unexpected internal error)
//   - Reporting fails (output error)
//   - Storage operations fail
//
// Parse errors for individual files are reported as warnings but don't fail
// the overall pipeline, allowing partial analysis when some files are malformed.
func (o *Orchestrator) Run(targetPath string) error {
	if o.config.Analysis.Diff.Enabled() {
		return o.runDiff(targetPath)
	}
	o.noteHistorySkipped()
	o.noteScope(targetPath)

	ctx := context.Background()

	// Start status reporting
	o.status.Start()
	defer o.status.Stop()

	// Stage 1: Load previous report for comparison
	if o.storage != nil && o.comparator != nil {
		o.status.Update("[LOAD] Loading previous report...")
	}
	previousReport, previousTimestamp := o.loadPreviousReport(ctx, o.projectDir(targetPath))

	// Stages 2 and 3: Parse the files and analyze their metrics
	result, err := o.fullResult(targetPath)
	if err != nil {
		return err
	}

	// Stage 4: Run comparison if enabled
	if previousReport != nil {
		o.status.Update("[COMPARE] Comparing with previous report...")
	}
	comparisonResult := o.runComparison(result, previousReport, previousTimestamp)
	o.warnOfMismatch(comparisonResult)

	// Stage 5: Generate report (clear status before output)
	o.status.Clear()
	o.result = result
	if err := o.writeReport(result, comparisonResult); err != nil {
		return err
	}

	// Stage 6: Save report to storage (non-fatal)
	o.saveReportIfEnabled(ctx, o.projectDir(targetPath), result)

	return nil
}

// analyzeProject parses and analyzes the whole project. It returns nil if there
// are no files to analyze.
func (o *Orchestrator) analyzeProject(targetPath string) (*analyzer.AnalysisResult, error) {
	if o.runs != nil {
		return o.analyzeRuns(targetPath, func(run *Orchestrator) (*analyzer.AnalysisResult, error) {
			return run.analyzeProject(targetPath)
		})
	}

	o.status.Update(fmt.Sprintf("[PARSE] Discovering %s files...", o.lang.DisplayName()))
	end := o.log.Phase("parse")
	fileMetrics, parseErrors := o.parseAndValidate(targetPath)
	end("files", len(fileMetrics), "failed", len(parseErrors))
	o.reportParseErrors(parseErrors)
	if len(fileMetrics) == 0 {
		return nil, nil
	}
	result, err := o.analyze(targetPath, fileMetrics) // Reports its own status
	if err == nil {
		o.addChurn(result, targetPath)
		o.addFileCoverage(result, targetPath)
		o.dropIgnored(result, targetPath)
	}
	return result, err
}

// checkFiles is what to do when there is nothing to analyze.
const checkFiles = "check the path, the language and the exclude patterns"

func (o *Orchestrator) noFilesError(targetPath string) error {
	if o.runs != nil {
		return problem.New(problem.NoFiles, "no source files of any supported language found to analyze in "+targetPath, checkFiles)
	}
	return problem.New(problem.NoFiles, fmt.Sprintf("no %s files found to analyze in %s", o.lang.DisplayName(), o.projectDir(targetPath)), checkFiles)
}

// parseAndValidate parses all source files for the detected language in the target path
func (o *Orchestrator) parseAndValidate(targetPath string) ([]*parser.FileMetrics, []error) {
	return o.parseDirs(targetPath)
}

// reportParseErrors reports parsing errors to the user (max 5 errors shown)
func (o *Orchestrator) reportParseErrors(parseErrors []error) {
	o.parseErrors = append(o.parseErrors, parseErrors...)
	if len(parseErrors) == 0 {
		return
	}

	var text strings.Builder // One write, so that other languages can't cut in
	fmt.Fprintf(&text, "Warning: %d files failed to parse:\n", len(parseErrors))
	maxErrors := 5
	for i, err := range parseErrors {
		if i >= maxErrors {
			fmt.Fprintf(&text, "  ... and %d more errors\n", len(parseErrors)-maxErrors)
			break
		}
		fmt.Fprintf(&text, "  - %v\n", err)
	}
	fmt.Fprintln(&text)
	fmt.Fprint(o.errOut(), text.String())
}

// errOut returns where warnings and notes go: o.stderr if set (tests),
// otherwise os.Stderr. stdout is reserved for the report. The log gets a copy.
func (o *Orchestrator) errOut() io.Writer {
	out := o.stderr
	if out == nil {
		out = os.Stderr
	}
	return o.log.Copy(out, "cra")
}

// Result returns the result of the last Run, or nil if no analysis has
// completed. Callers use it to decide the exit status after the report is out.
func (o *Orchestrator) Result() *analyzer.AnalysisResult {
	return o.result
}

// Close cleans up resources used by the orchestrator.
//
// This should be called when the orchestrator is no longer needed,
// particularly to properly close storage backends.
func (o *Orchestrator) Close() error {
	if o.storage != nil {
		return o.storage.Close()
	}
	return nil
}
