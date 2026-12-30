package reporter

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
)

// ruleWidth is the length of the lines under titles.
const ruleWidth = 60

// ConsoleReporter implements Reporter for console output.
//
// This reporter formats analysis results for terminal display with:
// - Colored severity indicators (❌/⚠️/ℹ️)
// - Formatted tables for metrics and comparisons
// - Verbose mode for detailed per-file breakdowns
// - Historical comparison summaries (Phase 3)
//
// The output is organized into logical sections:
// 1. Header with project info and timestamp
// 2. Comparison summary (if previous report exists)
// 3. Summary statistics
// 4. Aggregate metrics
// 5. Issues list (sorted by severity)
// 6. Largest files
// 7. Most complex functions
// 8. Maintainability
// 9. Hotspots
// 10. Code churn
// 11. Duplicate code
// 12. Custom metrics
// 13. Test coverage report
// 14. Dependency analysis
// 15. Detailed comparison (verbose mode)
// 16. Per-file details (verbose mode)
//
// Printing logic is split across:
// - console.go (this file): Main struct and Report() orchestration
// - console_printers.go: Individual section print methods
// - console_formatters.go: Formatting helper functions
type ConsoleReporter struct {
	config *config.OutputConfig
	output io.Writer
}

// NewConsoleReporter creates a new ConsoleReporter with the given configuration.
func NewConsoleReporter(cfg *config.OutputConfig) *ConsoleReporter {
	return &ConsoleReporter{
		config: cfg,
		output: os.Stdout,
	}
}

// Report outputs the analysis results to the console, or to the output file.
//
// It sorts issues by severity, then delegates to specialized print methods for
// each section.
//
// The report structure adapts based on:
// - Available data (coverage, dependencies, comparison)
// - Verbose mode setting
// - Issue count
func (cr *ConsoleReporter) Report(result *analyzer.AnalysisResult, comp *comparison.ComparisonResult) error {
	// Sort issues by severity
	analyzer.SortIssuesBySeverity(result.Issues)

	cr.output = os.Stdout
	if cr.config.OutputFile != "" {
		file, err := CreateOutputFile(cr.config.OutputFile)
		if err != nil {
			return CantWrite(cr.config.OutputFile, err)
		}
		defer file.Close()
		cr.output = file
	}

	cr.printReport(result, comp)
	return nil
}

// printReport prints every section that has data.
func (cr *ConsoleReporter) printReport(result *analyzer.AnalysisResult, comp *comparison.ComparisonResult) {
	cr.printHeader(result)

	// Phase 3: Comparison Summary (if available)
	if comp != nil {
		cr.printComparisonSummary(comp)
		fmt.Fprintln(cr.output)
	}

	// Summary
	cr.printSummary(result)
	fmt.Fprintln(cr.output)

	// Projects and languages (if the run was over several)
	for _, table := range breakdowns(result) {
		cr.printBreakdown(table)
		fmt.Fprintln(cr.output)
	}

	// Aggregate Metrics
	cr.printAggregateMetrics(result.Metrics)
	fmt.Fprintln(cr.output)

	// Issues
	if len(result.Issues) > 0 {
		cr.printIssues(result)
		fmt.Fprintln(cr.output)
	}
	cr.printPeople(result)
	cr.printMetrics(result)

	// Coverage Report
	if result.Coverage != nil {
		cr.printCoverageReport(result.Coverage)
		fmt.Fprintln(cr.output)
	}

	// Dependency Report
	if result.Dependencies != nil {
		cr.printDependencyReport(result.Dependencies)
		fmt.Fprintln(cr.output)
	}

	if cr.config.Verbose {
		cr.printVerboseDetails(result, comp)
	}

	cr.printIncompleteCoverageReminder(result.Coverage)
	fmt.Fprintln(cr.output, "Analysis complete.")
}

// printVerboseDetails prints what changed since the previous report, and every file.
func (cr *ConsoleReporter) printVerboseDetails(result *analyzer.AnalysisResult, comp *comparison.ComparisonResult) {
	if comp != nil {
		cr.printDetailedComparison(comp)
		fmt.Fprintln(cr.output)
	}
	cr.printFileDetails(result.Files)
	fmt.Fprintln(cr.output)
}

// printMetrics prints the sections on the size, complexity and history of the code.
func (cr *ConsoleReporter) printMetrics(result *analyzer.AnalysisResult) {
	// Largest Files
	if len(result.Metrics.LargestFiles) > 0 {
		cr.printLargestFiles(result.Metrics.LargestFiles)
		fmt.Fprintln(cr.output)
	}

	// Most Complex Functions
	if len(result.Metrics.MostComplexFunctions) > 0 {
		cr.printMostComplexFunctions(result.Metrics.MostComplexFunctions)
		fmt.Fprintln(cr.output)
	}

	// Maintainability, Hotspots, Code Churn, Duplicate Code and Custom Metrics
	cr.printMaintainability(result.Maintainability)
	cr.printHotspots(result.Hotspots)
	cr.printChurn(result.Churn)
	cr.printDuplicates(result.Duplicates)
	cr.printCustomMetrics(result.CustomMetrics)
}

// printHeader prints the title and what was analyzed, and when.
func (cr *ConsoleReporter) printHeader(result *analyzer.AnalysisResult) {
	fmt.Fprintln(cr.output, "Code Review Assistant - Analysis Report")
	fmt.Fprintln(cr.output, strings.Repeat("=", ruleWidth))
	fmt.Fprintln(cr.output)
	fmt.Fprintf(cr.output, "Project: %s\n", result.ProjectPath)
	if scope := formatScope(result.Scope); scope != "" {
		fmt.Fprintf(cr.output, "Scope: %s\n", scope)
	}
	if result.Preset != "" {
		fmt.Fprintf(cr.output, "Preset: %s\n", result.Preset)
	}
	if ignored := formatIgnored(result); ignored != "" {
		fmt.Fprintf(cr.output, "Ignored: %s\n", ignored)
	}
	fmt.Fprintf(cr.output, "Analyzed: %s\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Fprintln(cr.output)
}
