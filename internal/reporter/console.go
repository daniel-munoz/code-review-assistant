package reporter

import (
	"fmt"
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
}

// NewConsoleReporter creates a new ConsoleReporter with the given configuration.
func NewConsoleReporter(cfg *config.OutputConfig) *ConsoleReporter {
	return &ConsoleReporter{
		config: cfg,
	}
}

// Report outputs the analysis results to the console.
//
// This is the main orchestration method that coordinates all report sections.
// It sorts issues by severity, prints a formatted header, then delegates to
// specialized print methods for each section.
//
// The report structure adapts based on:
// - Available data (coverage, dependencies, comparison)
// - Verbose mode setting
// - Issue count
func (cr *ConsoleReporter) Report(result *analyzer.AnalysisResult, comp *comparison.ComparisonResult) error {
	// Sort issues by severity
	analyzer.SortIssuesBySeverity(result.Issues)

	printHeader(result)

	// Phase 3: Comparison Summary (if available)
	if comp != nil {
		cr.printComparisonSummary(comp)
		fmt.Println()
	}

	// Summary
	cr.printSummary(result)
	fmt.Println()

	// Projects and languages (if the run was over several)
	for _, table := range breakdowns(result) {
		cr.printBreakdown(table)
		fmt.Println()
	}

	// Aggregate Metrics
	cr.printAggregateMetrics(result.Metrics)
	fmt.Println()

	// Issues
	if len(result.Issues) > 0 {
		cr.printIssues(result)
		fmt.Println()
	}
	cr.printPeople(result)

	// Largest Files
	if len(result.Metrics.LargestFiles) > 0 {
		cr.printLargestFiles(result.Metrics.LargestFiles)
		fmt.Println()
	}

	// Most Complex Functions
	if len(result.Metrics.MostComplexFunctions) > 0 {
		cr.printMostComplexFunctions(result.Metrics.MostComplexFunctions)
		fmt.Println()
	}

	// Maintainability, Hotspots, Code Churn, Duplicate Code and Custom Metrics
	cr.printMaintainability(result.Maintainability)
	cr.printHotspots(result.Hotspots)
	cr.printChurn(result.Churn)
	printDuplicates(result.Duplicates)
	cr.printCustomMetrics(result.CustomMetrics)

	// Coverage Report
	if result.Coverage != nil {
		cr.printCoverageReport(result.Coverage)
		fmt.Println()
	}

	// Dependency Report
	if result.Dependencies != nil {
		cr.printDependencyReport(result.Dependencies)
		fmt.Println()
	}

	// Phase 3: Detailed Comparison (if available and verbose)
	if comp != nil && cr.config.Verbose {
		cr.printDetailedComparison(comp)
		fmt.Println()
	}

	// Verbose mode: per-file details
	if cr.config.Verbose {
		cr.printFileDetails(result.Files)
		fmt.Println()
	}

	cr.printIncompleteCoverageReminder(result.Coverage)
	fmt.Println("Analysis complete.")

	return nil
}

// printHeader prints the title and what was analyzed, and when.
func printHeader(result *analyzer.AnalysisResult) {
	fmt.Println("Code Review Assistant - Analysis Report")
	fmt.Println(strings.Repeat("=", ruleWidth))
	fmt.Println()
	fmt.Printf("Project: %s\n", result.ProjectPath)
	if scope := formatScope(result.Scope); scope != "" {
		fmt.Printf("Scope: %s\n", scope)
	}
	if result.Preset != "" {
		fmt.Printf("Preset: %s\n", result.Preset)
	}
	if ignored := formatIgnored(result); ignored != "" {
		fmt.Printf("Ignored: %s\n", ignored)
	}
	fmt.Printf("Analyzed: %s\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Println()
}
