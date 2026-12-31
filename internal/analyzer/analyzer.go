package analyzer

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/parallel"
	parserPkg "github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// Analyzer defines the interface for analyzing parsed code metrics
type Analyzer interface {
	// Analyze takes parsed file metrics and produces an analysis result
	Analyze(projectPath string, metrics []*parserPkg.FileMetrics) (*AnalysisResult, error)
}

// DetectorRunner runs anti-pattern detectors for a specific language.
// This interface decouples the analyzer from language-specific AST types.
type DetectorRunner interface {
	// RunDetectors analyzes a file and returns any issues found by enabled detectors.
	RunDetectors(cfg *config.AnalysisConfig, file *parserPkg.FileMetrics) []*detectors.Issue
}

// CoverageRunner runs test coverage analysis for a specific language.
type CoverageRunner interface {
	// RunCoverage runs test coverage analysis for the project. May return
	// partial results alongside a non-nil error (see language.CoverageRunner).
	RunCoverage(projectPath string, excludePatterns []string) ([]*coverage.PackageCoverage, error)
}

// DependencyAnalyzer analyzes dependencies for a specific language.
type DependencyAnalyzer interface {
	// Analyze extracts and categorizes dependencies from parsed files.
	Analyze(files []*parserPkg.FileMetrics) ([]*dependencies.PackageDependencies, error)
	// DetectCircularDependencies finds circular import chains.
	DetectCircularDependencies(files []*parserPkg.FileMetrics) ([]*dependencies.CircularDependency, error)
	// DependencyGraph returns which packages import which, with the circular
	// imports marked.
	DependencyGraph(files []*parserPkg.FileMetrics) (*dependencies.Graph, error)
}

// DeclaredDependencyLister is a DependencyAnalyzer that also reads the
// project's manifest files.
type DeclaredDependencyLister interface {
	// DeclaredDependencies returns the names of the packages that the manifest
	// files ask for, sorted.
	DeclaredDependencies() []string
}

// DependencyAnalyzerFactory creates a DependencyAnalyzer for a project.
type DependencyAnalyzerFactory func(projectPath string) (DependencyAnalyzer, error)

// MetricsAnalyzer implements Analyzer for basic metrics analysis
type MetricsAnalyzer struct {
	config             *config.AnalysisConfig
	detectorRunner     DetectorRunner
	coverageRunner     CoverageRunner
	depAnalyzerFactory DependencyAnalyzerFactory
	status             status.Reporter
	projectPath        string
	workers            int             // Number of parallel workers (0=auto, 1=sequential)
	log                *logging.Logger // nil if it is off
	coverageScope      CoverageScope   // nil if all results are in scope
}

// CoverageScope returns which coverage results, by package path, are about the
// given files.
type CoverageScope func(files []*FileAnalysis) (inScope func(packagePath string) bool)

// NewAnalyzer creates a new MetricsAnalyzer with language-specific components.
//
// Parameters:
//   - cfg: Analysis configuration with thresholds and settings
//   - statusReporter: Reporter for live status updates
//   - detectorRunner: Language-specific detector runner
//   - coverageRunner: Language-specific coverage runner (can be nil)
//   - depAnalyzerFactory: Factory to create dependency analyzer (can be nil)
func NewAnalyzer(
	cfg *config.AnalysisConfig,
	statusReporter status.Reporter,
	detectorRunner DetectorRunner,
	coverageRunner CoverageRunner,
	depAnalyzerFactory DependencyAnalyzerFactory,
) *MetricsAnalyzer {
	workers := cfg.Workers
	if workers == 0 {
		workers = runtime.NumCPU()
	}
	return &MetricsAnalyzer{
		config:             cfg,
		detectorRunner:     detectorRunner,
		coverageRunner:     coverageRunner,
		depAnalyzerFactory: depAnalyzerFactory,
		status:             statusReporter,
		workers:            workers,
	}
}

// SetLog makes the analyzer log its phases, and the warnings that it prints.
func (ma *MetricsAnalyzer) SetLog(log *logging.Logger) { ma.log = log }

// SetCoverageScope limits the issues about low coverage to the analyzed files.
// Without it, they are about every coverage result.
func (ma *MetricsAnalyzer) SetCoverageScope(scope CoverageScope) { ma.coverageScope = scope }

// stderr returns where the warnings of a phase go.
func (ma *MetricsAnalyzer) stderr(phase string) io.Writer { return ma.log.Copy(os.Stderr, phase) }

// Analyze performs comprehensive code quality analysis on parsed file metrics.
//
// This is the main analysis pipeline that orchestrates all analysis phases:
//
// 1. Metrics Aggregation:
//   - Accumulates file and function counts
//   - Detects large files and long functions
//   - Identifies high-complexity functions
//
// 2. Anti-Pattern Detection:
//   - Runs all enabled detectors (parameters, nesting, returns, magic numbers, etc.)
//   - Requires re-parsing to obtain AST for pattern matching
//
// 3. Statistical Analysis:
//   - Calculates aggregate metrics (averages, percentiles)
//   - Identifies outliers (largest files, most complex functions)
//   - Computes overall comment ratio
//   - Averages the maintainability index per package and over the project
//
// 4. Coverage Analysis (optional):
//   - Runs go test -cover if enabled
//   - Detects packages below coverage threshold
//
// 5. Dependency Analysis:
//   - Categorizes imports (stdlib, internal, external)
//   - Detects circular dependencies
//   - Identifies packages with too many dependencies
//
// The function is fault-tolerant: coverage and dependency failures produce
// warnings but don't fail the entire analysis.
//
// Returns a complete AnalysisResult with all findings, or an error if the
// core analysis cannot be completed.
func (ma *MetricsAnalyzer) Analyze(projectPath string, metrics []*parserPkg.FileMetrics) (*AnalysisResult, error) {
	result := &AnalysisResult{
		ProjectPath: projectPath,
		TotalFiles:  len(metrics),
		Files:       make([]*FileAnalysis, 0, len(metrics)),
		Issues:      make([]*Issue, 0),
	}

	// Process all files and collect function metrics
	end := ma.log.Phase("analyze")
	ma.status.Update("[ANALYZE] Processing files...")
	allFunctions := ma.processAllFiles(result, metrics)

	// Calculate aggregate metrics
	ma.status.Update("[ANALYZE] Calculating metrics...")
	result.Metrics = calculateAggregateMetrics(metrics, allFunctions)
	result.Maintainability = maintainabilityOf(result.Files)

	// Check overall code quality
	ma.checkOverallQuality(result)
	end("files", len(metrics), "functions", len(allFunctions), "issues", len(result.Issues))

	// Run additional analyses (coverage and dependencies)
	ma.runCoverageIfEnabled(projectPath, result)
	ma.runDependencyAnalysis(projectPath, metrics, result)

	return result, nil
}

// processAllFiles processes each file, collecting metrics and issues
func (ma *MetricsAnalyzer) processAllFiles(result *AnalysisResult, metrics []*parserPkg.FileMetrics) []*parserPkg.FunctionMetrics {
	var allFunctions []*parserPkg.FunctionMetrics
	if ma.workers == 1 {
		allFunctions = ma.processAllFilesSequential(result, metrics)
	} else {
		allFunctions = ma.processAllFilesParallel(result, metrics)
	}

	// Sort files by path for deterministic output ordering (applies to both modes)
	sort.Slice(result.Files, func(i, j int) bool {
		return result.Files[i].Path < result.Files[j].Path
	})

	return allFunctions
}

// processAllFilesSequential processes files one at a time (original implementation).
func (ma *MetricsAnalyzer) processAllFilesSequential(result *AnalysisResult, metrics []*parserPkg.FileMetrics) []*parserPkg.FunctionMetrics {
	var allFunctions []*parserPkg.FunctionMetrics

	for _, fileMetrics := range metrics {
		// Update totals
		result.TotalLines += fileMetrics.TotalLines
		result.TotalCodeLines += fileMetrics.CodeLines
		result.TotalFunctions += len(fileMetrics.Functions)

		// Process file
		fileAnalysis := ma.createFileAnalysis(fileMetrics)
		result.Files = append(result.Files, fileAnalysis)

		// Check file-level issues
		result.Issues = append(result.Issues, ma.fileIssues(fileAnalysis)...)

		// Check function-level issues and collect functions
		for _, fn := range fileMetrics.Functions {
			allFunctions = append(allFunctions, fn)
			result.Issues = append(result.Issues, ma.functionIssues(fileMetrics, fn)...)
		}

		// Run anti-pattern detectors
		detectorIssues := ma.runDetectors(fileMetrics)
		result.Issues = append(result.Issues, detectorIssues...)
	}

	return allFunctions
}

// fileResult holds the result of processing a single file.
type fileResult struct {
	analysis  *FileAnalysis
	issues    []*Issue
	functions []*parserPkg.FunctionMetrics
	lines     int
	codeLines int
	funcCount int
}

// processAllFilesParallel processes files concurrently using a worker pool.
func (ma *MetricsAnalyzer) processAllFilesParallel(result *AnalysisResult, metrics []*parserPkg.FileMetrics) []*parserPkg.FunctionMetrics {
	progressReporter := parallel.NewProgressReporter(ma.status, "[ANALYZE] Processing files", len(metrics))

	// Create worker pool to process files
	pool := parallel.NewWorkerPool(ma.workers, func(fileMetrics *parserPkg.FileMetrics) fileResult {
		fr := fileResult{
			analysis:  ma.createFileAnalysis(fileMetrics),
			functions: fileMetrics.Functions,
			lines:     fileMetrics.TotalLines,
			codeLines: fileMetrics.CodeLines,
			funcCount: len(fileMetrics.Functions),
		}

		// Check file-level and function-level issues
		fr.issues = ma.fileIssues(fr.analysis)
		for _, fn := range fileMetrics.Functions {
			fr.issues = append(fr.issues, ma.functionIssues(fileMetrics, fn)...)
		}

		// Run anti-pattern detectors
		fr.issues = append(fr.issues, ma.runDetectors(fileMetrics)...)

		progressReporter.RecordProgress(filepath.Base(fileMetrics.FilePath))
		return fr
	})
	pool.Start()

	// Submit all files in a goroutine
	go func() {
		for _, fm := range metrics {
			pool.Submit(fm)
		}
		pool.Close()
	}()

	// Collect results (single-threaded - no mutex needed)
	var allFunctions []*parserPkg.FunctionMetrics

	for fr := range pool.Results() {
		result.TotalLines += fr.lines
		result.TotalCodeLines += fr.codeLines
		result.TotalFunctions += fr.funcCount
		result.Files = append(result.Files, fr.analysis)
		result.Issues = append(result.Issues, fr.issues...)
		allFunctions = append(allFunctions, fr.functions...)
	}

	return allFunctions
}

// createFileAnalysis creates a file analysis record
func (ma *MetricsAnalyzer) createFileAnalysis(fileMetrics *parserPkg.FileMetrics) *FileAnalysis {
	return &FileAnalysis{
		Path:      fileMetrics.FilePath,
		Metrics:   fileMetrics,
		LargeFile: fileMetrics.TotalLines > ma.config.LargeFileThreshold,

		Maintainability: fileMaintainability(fileMetrics),
	}
}

// fileIssues checks for file-level issues like large files
func (ma *MetricsAnalyzer) fileIssues(file *FileAnalysis) []*Issue {
	if !file.LargeFile {
		return nil
	}
	return []*Issue{{
		Severity:  "warning",
		Type:      "large_file",
		File:      file.Path,
		Line:      0,
		Message:   "File exceeds size threshold",
		Value:     file.Metrics.TotalLines,
		Threshold: ma.config.LargeFileThreshold,
	}}
}

// functionIssues checks a function against the length, complexity and
// maintainability thresholds
func (ma *MetricsAnalyzer) functionIssues(file *parserPkg.FileMetrics, fn *parserPkg.FunctionMetrics) []*Issue {
	var issues []*Issue
	add := func(typ, message string, value, threshold int) {
		if value > threshold {
			issues = append(issues, &Issue{
				Severity:  "warning",
				Type:      typ,
				File:      file.FilePath,
				Line:      fn.StartLine,
				EndLine:   fn.EndLine,
				Function:  fn.FullName(),
				Message:   message,
				Value:     value,
				Threshold: threshold,
			})
		}
	}
	add("long_function", "Function exceeds length threshold", fn.Lines, ma.config.LongFunctionThreshold)
	add("high_complexity", "Function has high cyclomatic complexity", fn.Complexity, ma.config.ComplexityThreshold)
	if issue := maintainabilityIssue(file, fn, ma.config.MinMaintainability); issue != nil {
		issues = append(issues, issue)
	}
	return issues
}

// checkOverallQuality checks overall code quality metrics
func (ma *MetricsAnalyzer) checkOverallQuality(result *AnalysisResult) {
	if result.Metrics.CommentRatio < ma.config.MinCommentRatio {
		result.Issues = append(result.Issues, &Issue{
			Severity:  "info",
			Type:      "low_comment_ratio",
			File:      "",
			Line:      0,
			Message:   "Overall comment ratio is below recommended threshold",
			Value:     int(result.Metrics.CommentRatio * constants.PercentageMultiplier),
			Threshold: int(ma.config.MinCommentRatio * constants.PercentageMultiplier),
		})
	}
}

// runCoverageIfEnabled runs coverage analysis if enabled in config
func (ma *MetricsAnalyzer) runCoverageIfEnabled(projectPath string, result *AnalysisResult) {
	if !ma.config.EnableCoverage || ma.coverageRunner == nil {
		return
	}

	defer ma.log.Phase("coverage")()
	coverageResults, err := ma.coverageRunner.RunCoverage(projectPath, ma.config.ExcludePatterns)
	if err != nil {
		ma.status.Clear() // the status line has no newline to end it
		var unavailable *coverage.UnavailableError
		if errors.As(err, &unavailable) {
			fmt.Fprintf(ma.stderr("coverage"), "Coverage skipped: %v\n", unavailable)
			return
		}
		if len(coverageResults) == 0 {
			fmt.Fprintf(ma.stderr("coverage"), "Warning: Coverage analysis failed: %v\n", err)
			return
		}
		// Partial results (e.g. reports salvaged from a Gradle run where some
		// tests failed): use them, but keep the failure visible.
		fmt.Fprintf(ma.stderr("coverage"), "Warning: %v\n", err)
	}

	result.Coverage = ma.analyzeCoverage(coverageResults, result)
	if err != nil {
		result.Coverage.Incomplete = incompleteDetails(err)
	}
}

// incompleteDetails describes partial coverage from the error that came with
// it. An error without details gives only its first line as the reason.
func incompleteDetails(err error) *coverage.Incomplete {
	var incomplete *coverage.IncompleteError
	if errors.As(err, &incomplete) {
		return &incomplete.Details
	}
	reason, _, _ := strings.Cut(err.Error(), "\n")
	return &coverage.Incomplete{Reason: reason, MissingModules: []coverage.MissingModule{}}
}

// runDependencyAnalysis runs dependency analysis if possible
func (ma *MetricsAnalyzer) runDependencyAnalysis(projectPath string, metrics []*parserPkg.FileMetrics, result *AnalysisResult) {
	if ma.depAnalyzerFactory == nil {
		return
	}

	ma.status.Update("[ANALYZE] Analyzing dependencies...")
	defer ma.log.Phase("dependencies")()
	depAnalyzer, err := ma.depAnalyzerFactory(projectPath)
	if err != nil {
		fmt.Fprintf(ma.stderr("dependencies"), "Warning: Dependency analysis failed: %v\n", err)
		return
	}
	if depAnalyzer == nil {
		// Dependency analysis not available for this language
		return
	}

	result.Dependencies = ma.analyzeDependenciesWithRunner(depAnalyzer, metrics, result)
	if lister, ok := depAnalyzer.(DeclaredDependencyLister); ok && result.Dependencies != nil {
		result.Dependencies.DeclaredDependencies = lister.DeclaredDependencies()
	}
}

// runDetectors delegates to the language-specific detector runner
func (ma *MetricsAnalyzer) runDetectors(file *parserPkg.FileMetrics) []*Issue {
	if ma.detectorRunner == nil {
		return nil
	}
	detectorIssues := ma.detectorRunner.RunDetectors(ma.config, file)
	// Convert from detectors.Issue to analyzer.Issue (they're the same type via alias)
	issues := make([]*Issue, len(detectorIssues))
	for i, issue := range detectorIssues {
		issues[i] = issue
	}
	return issues
}

// analyzeCoverage processes coverage results and creates a coverage report
func (ma *MetricsAnalyzer) analyzeCoverage(coverageResults []*coverage.PackageCoverage, result *AnalysisResult) *CoverageReport {
	report := &CoverageReport{
		Packages:         make([]*PackageCoverage, 0, len(coverageResults)),
		AverageCoverage:  0,
		LowCoverageCount: 0,
	}

	inScope := func(string) bool { return true }
	if ma.coverageScope != nil {
		inScope = ma.coverageScope(result.Files)
	}
	var totalCoverage float64
	var packageCount int

	for _, pkgCov := range coverageResults {
		// Convert to analyzer PackageCoverage type
		analyzedPkg := &PackageCoverage{
			PackagePath: pkgCov.PackagePath,
			Coverage:    pkgCov.Coverage,
			Error:       pkgCov.Error,
			Skipped:     pkgCov.Skipped,
		}
		report.Packages = append(report.Packages, analyzedPkg)

		// Skip packages with errors or no tests for average calculation
		if pkgCov.Error != "" || pkgCov.Skipped {
			continue
		}

		// Count for average
		totalCoverage += pkgCov.Coverage
		packageCount++

		// Check if below threshold
		if pkgCov.Coverage < ma.config.MinCoverageThreshold {
			report.LowCoverageCount++
			if !inScope(pkgCov.PackagePath) {
				continue
			}

			// Create issue for low coverage
			result.Issues = append(result.Issues, &Issue{
				Severity:  "warning",
				Type:      "low_coverage",
				File:      "",
				Line:      0,
				Message:   fmt.Sprintf("Package %s has low test coverage", pkgCov.PackagePath),
				Value:     int(pkgCov.Coverage),
				Threshold: int(ma.config.MinCoverageThreshold),
			})
		}
	}

	// Calculate average coverage
	if packageCount > 0 {
		report.AverageCoverage = totalCoverage / float64(packageCount)
	}

	return report
}

// analyzeDependenciesWithRunner processes dependency analysis using the DependencyAnalyzer interface
func (ma *MetricsAnalyzer) analyzeDependenciesWithRunner(depAnalyzer DependencyAnalyzer, metrics []*parserPkg.FileMetrics, result *AnalysisResult) *DependencyReport {
	// Analyze dependencies
	packageDeps, err := depAnalyzer.Analyze(metrics)
	if err != nil {
		fmt.Fprintf(ma.stderr("dependencies"), "Warning: Failed to analyze dependencies: %v\n", err)
		return nil
	}

	// Detect circular dependencies if enabled
	var circularDeps []*CircularDependency
	if ma.config.DetectCircularDeps {
		depCircular, err := depAnalyzer.DetectCircularDependencies(metrics)
		if err != nil {
			fmt.Fprintf(ma.stderr("dependencies"), "Warning: Failed to detect circular dependencies: %v\n", err)
		} else {
			// Convert from dependencies.CircularDependency to analyzer.CircularDependency
			for _, cd := range depCircular {
				circularDeps = append(circularDeps, &CircularDependency{
					Cycle: cd.Cycle,
				})
			}
		}
	}

	report := &DependencyReport{
		Packages:             make([]*PackageDependencies, 0, len(packageDeps)),
		CircularDependencies: circularDeps,
		TotalPackages:        len(packageDeps),
		HighImportCount:      0,
		HighExternalCount:    0,
		Graph:                ma.dependencyGraph(depAnalyzer, metrics),
	}

	// A diff run has the packages of the whole project, but its issues are about
	// what changed.
	analyzed := make(map[string]bool, len(metrics))
	for _, file := range metrics {
		analyzed[file.FilePath] = true
	}
	for _, pkgDep := range packageDeps {
		report.Packages = append(report.Packages, &PackageDependencies{
			PackageName:         pkgDep.PackageName,
			StdlibImports:       emptyIfNil(pkgDep.StdlibImports),
			InternalImports:     emptyIfNil(pkgDep.InternalImports),
			ExternalImports:     emptyIfNil(pkgDep.ExternalImports),
			TotalImports:        pkgDep.TotalImports,
			ExternalImportCount: pkgDep.ExternalImportCount,
		})
		if pkgDep.TotalImports > ma.config.MaxImports {
			report.HighImportCount++
		}
		if pkgDep.ExternalImportCount > ma.config.MaxExternalDependencies {
			report.HighExternalCount++
		}
		if len(pkgDep.Files) == 0 || slices.ContainsFunc(pkgDep.Files, func(path string) bool { return analyzed[path] }) {
			result.Issues = append(result.Issues, ma.importIssues(pkgDep)...)
		}
	}

	// Create issues for circular dependencies
	for _, cd := range circularDeps {
		result.Issues = append(result.Issues, &Issue{
			Severity: "error",
			Type:     "circular_dependency",
			File:     "",
			Line:     0,
			Message:  fmt.Sprintf("Circular dependency detected: %s", formatCycle(cd.Cycle)),
		})
	}

	return report
}

// importIssues returns the issues about how much a package imports.
func (ma *MetricsAnalyzer) importIssues(pkg *dependencies.PackageDependencies) []*Issue {
	var issues []*Issue
	if pkg.TotalImports > ma.config.MaxImports {
		issues = append(issues, &Issue{
			Severity:  "warning",
			Type:      "too_many_imports",
			Message:   fmt.Sprintf("Package %s has too many imports", pkg.PackageName),
			Value:     pkg.TotalImports,
			Threshold: ma.config.MaxImports,
		})
	}
	if pkg.ExternalImportCount > ma.config.MaxExternalDependencies {
		issues = append(issues, &Issue{
			Severity:  "info",
			Type:      "too_many_external_deps",
			Message:   fmt.Sprintf("Package %s has too many external dependencies", pkg.PackageName),
			Value:     pkg.ExternalImportCount,
			Threshold: ma.config.MaxExternalDependencies,
		})
	}
	return issues
}

// dependencyGraph returns the project's dependency graph, or nil if it can't be
// built. Cycles are marked only when the configuration asks to detect them.
func (ma *MetricsAnalyzer) dependencyGraph(depAnalyzer DependencyAnalyzer, metrics []*parserPkg.FileMetrics) *dependencies.Graph {
	graph, err := depAnalyzer.DependencyGraph(metrics)
	if err != nil {
		fmt.Fprintf(ma.stderr("dependencies"), "Warning: Failed to build the dependency graph: %v\n", err)
		return nil
	}
	if !ma.config.DetectCircularDeps {
		for i := range graph.Edges {
			graph.Edges[i].Cyclic = false
		}
	}
	return graph
}

// emptyIfNil returns an empty slice for a nil one, so that JSON reports get []
// instead of null.
func emptyIfNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// formatCycle returns a human-readable representation of a circular dependency
func formatCycle(cycle []string) string {
	if len(cycle) == 0 {
		return ""
	}
	result := ""
	for i, pkg := range cycle {
		if i > 0 {
			result += " -> "
		}
		result += pkg
	}
	return result
}
