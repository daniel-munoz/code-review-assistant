package reporter

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/olekukonko/tablewriter"
)

// printSummary prints the summary statistics
func (cr *ConsoleReporter) printSummary(result *analyzer.AnalysisResult) {
	fmt.Fprintln(cr.output, "SUMMARY")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))

	data := [][]string{
		{"Total Files", formatNumber(result.TotalFiles)},
		{"Total Lines", formatNumber(result.TotalLines)},
		{"Code Lines", fmt.Sprintf("%s (%.1f%%)", formatNumber(result.TotalCodeLines), percentage(result.TotalCodeLines, result.TotalLines))},
		{"Comment Lines", fmt.Sprintf("%d (%.1f%%)", result.TotalLines-result.TotalCodeLines-(result.TotalLines-result.TotalCodeLines-sumCommentLines(result)), percentage(sumCommentLines(result), result.TotalLines))},
		{"Blank Lines", fmt.Sprintf("%d (%.1f%%)", result.TotalLines-result.TotalCodeLines-sumCommentLines(result), percentage(result.TotalLines-result.TotalCodeLines-sumCommentLines(result), result.TotalLines))},
		{"Total Functions", formatNumber(result.TotalFunctions)},
	}
	if m := result.Maintainability; m != nil {
		data = append(data, []string{"Maintainability Index", describeScore(m.Score)})
	}

	table := tablewriter.NewWriter(cr.output)
	table.SetHeader([]string{"Metric", "Value"})
	table.SetBorder(false)
	table.SetColumnSeparator("")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.AppendBulk(data)
	table.Render()
}

// printBreakdown prints the numbers of each language or project side by side.
func (cr *ConsoleReporter) printBreakdown(b breakdown) {
	fmt.Fprintln(cr.output, strings.ToUpper(b.Title))
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))

	table := tablewriter.NewWriter(cr.output)
	table.SetHeader(b.Columns)
	table.SetAutoWrapText(false)
	table.SetBorder(false)
	table.SetColumnSeparator("")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.AppendBulk(b.Rows)
	table.Render()
}

// printAggregateMetrics prints aggregate code quality metrics
func (cr *ConsoleReporter) printAggregateMetrics(metrics *analyzer.AggregateMetrics) {
	fmt.Fprintln(cr.output, "AGGREGATE METRICS")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))

	data := [][]string{
		{"Average Function Length", fmt.Sprintf("%.1f lines", metrics.AverageFunctionLength)},
		{"Function Length (95th %%ile)", fmt.Sprintf("%d lines", metrics.FunctionLengthP95)},
		{"Comment Ratio", fmt.Sprintf("%.1f%%", metrics.CommentRatio*100)},
		{"Average Complexity", fmt.Sprintf("%.1f", metrics.AverageComplexity)},
		{"Complexity (95th %%ile)", fmt.Sprintf("%d", metrics.ComplexityP95)},
	}

	table := tablewriter.NewWriter(cr.output)
	table.SetBorder(false)
	table.SetColumnSeparator("")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.AppendBulk(data)
	table.Render()
}

// printIssues displays all detected issues with contextual formatting.
//
// This function handles different issue types with appropriate visual markers
// and formatting. Each issue displays:
// - Severity icon (❌ for errors, ⚠️ for warnings, ℹ️ for info)
// - File location with optional line number
// - Function name (if applicable)
// - Issue-specific metrics (value vs threshold)
//
// Issues are expected to be pre-sorted by severity using SortIssuesBySeverity.
// A run over several languages has a group for each language.
// The function adapts its output based on issue type to provide the most
// relevant information for each category.
func (cr *ConsoleReporter) printIssues(result *analyzer.AnalysisResult) {
	fmt.Fprintf(cr.output, "ISSUES FOUND (%d)\n", len(result.Issues))
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))

	for _, group := range groupIssues(result) {
		if group.Title != "" {
			fmt.Fprintf(cr.output, "%s\n\n", group.Title)
		}
		cr.printIssueList(group.Issues)
	}
}

func (cr *ConsoleReporter) printIssueList(issues []*analyzer.Issue) {
	for _, issue := range issues {
		// Icon based on severity
		icon := ""
		switch issue.Severity {
		case "error":
			icon = "❌"
		case "warning":
			icon = "⚠️ "
		case "info":
			icon = "ℹ️ "
		}

		fmt.Fprintf(cr.output, "%s [%s] %s\n", icon, strings.ToUpper(issue.Severity), issue.Message)

		if issue.File != "" {
			fmt.Fprintf(cr.output, "  File: %s", formatPath(issue.File))
			if issue.Line > 0 {
				fmt.Fprintf(cr.output, ":%d", issue.Line)
			}
			fmt.Fprintln(cr.output)
		}

		if issue.Function != "" {
			fmt.Fprintf(cr.output, "  Function: %s\n", issue.Function)
		}

		if label, value := IssueDetail(issue); label != "" {
			fmt.Fprintf(cr.output, "  %s: %s\n", label, value)
		}
		cr.printSuggestions(issue)
		for _, d := range BlameDetails(issue) {
			fmt.Fprintf(cr.output, "  %s: %s\n", d.Label, d)
		}

		fmt.Fprintln(cr.output)
	}
}

// printLargestFiles prints the largest files by line count
func (cr *ConsoleReporter) printLargestFiles(files []*analyzer.FileSize) {
	fmt.Fprintln(cr.output, "LARGEST FILES")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))

	data := make([][]string, 0, len(files))
	for i, file := range files {
		data = append(data, []string{
			fmt.Sprintf("%d.", i+1),
			formatPath(file.Path),
			fmt.Sprintf("%d lines", file.Lines),
		})
	}

	table := tablewriter.NewWriter(cr.output)
	table.SetBorder(false)
	table.SetColumnSeparator("")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.AppendBulk(data)
	table.Render()
}

// printMostComplexFunctions prints functions with highest cyclomatic complexity
func (cr *ConsoleReporter) printMostComplexFunctions(functions []*analyzer.FunctionInfo) {
	fmt.Fprintln(cr.output, "MOST COMPLEX FUNCTIONS")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))

	data := make([][]string, 0, len(functions))
	for i, fn := range functions {
		data = append(data, []string{
			fmt.Sprintf("%d.", i+1),
			fn.Function,
			fmt.Sprintf("CC=%d", fn.Complexity),
			fmt.Sprintf("%d lines", fn.Lines),
			formatPath(fn.File),
		})
	}

	table := tablewriter.NewWriter(cr.output)
	table.SetBorder(false)
	table.SetColumnSeparator("")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.AppendBulk(data)
	table.Render()
}

// printCoverageReport prints test coverage statistics
func (cr *ConsoleReporter) printCoverageReport(coverage *analyzer.CoverageReport) {
	fmt.Fprintln(cr.output, "TEST COVERAGE")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))

	// Summary
	data := [][]string{
		{"Average Coverage", formatAverageCoverage(coverage)},
		{"Total Packages", fmt.Sprintf("%d", len(coverage.Packages))},
	}

	if coverage.LowCoverageCount > 0 {
		data = append(data, []string{"Packages Below Threshold", fmt.Sprintf("%d", coverage.LowCoverageCount)})
	}

	table := tablewriter.NewWriter(cr.output)
	table.SetBorder(false)
	table.SetAutoWrapText(false) // keep the incomplete marker on one line
	table.SetColumnSeparator("")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.AppendBulk(data)
	table.Render()

	cr.printMissingModules(coverage.Incomplete)

	// Verbose mode: per-package details
	if cr.config.Verbose && len(coverage.Packages) > 0 {
		fmt.Fprintln(cr.output)
		fmt.Fprintln(cr.output, "Package Coverage Details:")
		fmt.Fprintln(cr.output)

		packageData := make([][]string, 0, len(coverage.Packages))
		for _, pkg := range coverage.Packages {
			status := ""
			if pkg.Error != "" {
				status = fmt.Sprintf("Error: %s", pkg.Error)
			} else if pkg.Skipped {
				status = "No tests"
			} else {
				status = fmt.Sprintf("%.1f%%", pkg.Coverage)
			}

			packageData = append(packageData, []string{
				pkg.PackagePath,
				status,
			})
		}

		pkgTable := tablewriter.NewWriter(cr.output)
		pkgTable.SetHeader([]string{"Package", "Coverage"})
		pkgTable.SetBorder(false)
		pkgTable.SetColumnSeparator(" | ")
		pkgTable.SetAlignment(tablewriter.ALIGN_LEFT)
		pkgTable.AppendBulk(packageData)
		pkgTable.Render()
	}
}

// printMissingModules lists the modules that partial coverage leaves out.
func (cr *ConsoleReporter) printMissingModules(incomplete *coverage.Incomplete) {
	if incomplete == nil || len(incomplete.MissingModules) == 0 {
		return
	}
	fmt.Fprintln(cr.output)
	fmt.Fprintln(cr.output, "Modules without coverage:")
	for _, m := range incomplete.MissingModules {
		fmt.Fprintf(cr.output, "  %s: %s\n", m.Name, m.Reason)
	}
}

// printIncompleteCoverageReminder repeats at the end of the report that
// coverage is partial, because its section is easy to miss in a long report.
func (cr *ConsoleReporter) printIncompleteCoverageReminder(coverage *analyzer.CoverageReport) {
	if coverage != nil && coverage.Incomplete != nil {
		fmt.Fprintf(cr.output, "⚠️  Coverage is incomplete: %s.\n", coverage.Incomplete.Summary())
	}
}

// printDependencyReport displays package dependency analysis results.
//
// This function provides both summary statistics and detailed breakdowns:
// - Total package count
// - Packages exceeding import thresholds
// - Packages with high external dependency counts
// - Circular dependency warnings with cycle visualization
//
// In verbose mode, it also shows per-package details including:
// - Import categorization (stdlib, internal, external)
// - List of external dependencies
//
// Circular dependencies are highlighted with warning icons and formatted
// as dependency chains (A -> B -> C -> A) for easy identification.
func (cr *ConsoleReporter) printDependencyReport(dependencies *analyzer.DependencyReport) {
	fmt.Fprintln(cr.output, "DEPENDENCIES")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))

	// Summary
	data := [][]string{
		{"Total Packages", fmt.Sprintf("%d", dependencies.TotalPackages)},
	}

	if declared := len(dependencies.DeclaredDependencies); declared > 0 {
		data = append(data, []string{"Declared Dependencies", fmt.Sprintf("%d", declared)})
	}

	if dependencies.HighImportCount > 0 {
		data = append(data, []string{"Packages with High Imports", fmt.Sprintf("%d", dependencies.HighImportCount)})
	}

	if dependencies.HighExternalCount > 0 {
		data = append(data, []string{"Packages with High External Deps", fmt.Sprintf("%d", dependencies.HighExternalCount)})
	}

	if len(dependencies.CircularDependencies) > 0 {
		data = append(data, []string{"Circular Dependencies", fmt.Sprintf("%d", len(dependencies.CircularDependencies))})
	}

	table := tablewriter.NewWriter(cr.output)
	table.SetBorder(false)
	table.SetColumnSeparator("")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.AppendBulk(data)
	table.Render()

	if len(dependencies.DeclaredDependencies) > 0 {
		fmt.Fprintf(cr.output, "\nDeclared: %s\n", strings.Join(dependencies.DeclaredDependencies, ", "))
	}

	// Show circular dependencies if found
	if len(dependencies.CircularDependencies) > 0 {
		fmt.Fprintln(cr.output)
		fmt.Fprintln(cr.output, "⚠️  Circular Dependencies Detected:")
		for i, cd := range dependencies.CircularDependencies {
			fmt.Fprintf(cr.output, "  %d. %s\n", i+1, formatDependencyCycle(cd.Cycle))
		}
	}

	if cr.config.Verbose && len(dependencies.Packages) > 0 {
		cr.printPackageDependencies(dependencies.Packages)
	}
}

// printPackageDependencies prints the imports of each package (verbose mode).
func (cr *ConsoleReporter) printPackageDependencies(packages []*analyzer.PackageDependencies) {
	fmt.Fprintln(cr.output)
	fmt.Fprintln(cr.output, "Package Dependency Details:")
	fmt.Fprintln(cr.output)

	for _, pkg := range packages {
		fmt.Fprintf(cr.output, "%s:\n", pkg.PackageName)
		fmt.Fprintf(cr.output, "  Total Imports: %d (Stdlib: %d, Internal: %d, External: %d)\n",
			pkg.TotalImports,
			len(pkg.StdlibImports),
			len(pkg.InternalImports),
			len(pkg.ExternalImports))

		if len(pkg.ExternalImports) > 0 {
			fmt.Fprintf(cr.output, "  External Dependencies: %s\n", strings.Join(pkg.ExternalImports, ", "))
		}
		fmt.Fprintln(cr.output)
	}
}

// printFileDetails prints detailed per-file metrics (verbose mode)
func (cr *ConsoleReporter) printFileDetails(files []*analyzer.FileAnalysis) {
	fmt.Fprintln(cr.output, "FILE DETAILS")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))

	for _, file := range files {
		fmt.Fprintf(cr.output, "\n%s\n", formatPath(file.Path))
		fmt.Fprintf(cr.output, "  Lines: %d (Code: %d, Comments: %d, Blank: %d)\n",
			file.Metrics.TotalLines,
			file.Metrics.CodeLines,
			file.Metrics.CommentLines,
			file.Metrics.BlankLines)
		fmt.Fprintf(cr.output, "  Functions: %d\n", len(file.Metrics.Functions))
		fmt.Fprintf(cr.output, "  Comment Ratio: %.1f%%\n", file.Metrics.CommentRatio()*100)
		if file.Maintainability != nil {
			fmt.Fprintf(cr.output, "  Maintainability: %s\n", describeScore(*file.Maintainability))
		}
		if file.Churn != nil {
			fmt.Fprintf(cr.output, "  Churn: %s\n", describeChurn(file.Churn))
		}
		if file.Hotspot != nil {
			fmt.Fprintf(cr.output, "  Hotspot Score: %s\n", describeHotspot(file.Hotspot))
		}
		if owners := describeOwners(file); owners != "" {
			fmt.Fprintf(cr.output, "  Owners: %s\n", owners)
		}

		if file.LargeFile {
			fmt.Fprintln(cr.output, "  ⚠️  Large file")
		}
	}
}

// printComparisonSummary prints a summary of changes compared to the previous report
func (cr *ConsoleReporter) printComparisonSummary(comp *comparison.ComparisonResult) {
	fmt.Fprintln(cr.output, "COMPARISON WITH PREVIOUS REPORT")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))
	fmt.Fprintf(cr.output, "Previous: %s\n", comp.PreviousTimestamp.Format("2006-01-02 15:04:05"))
	for _, note := range []string{comp.PresetMismatchNote(), comp.LanguageMismatchNote(), comp.CoverageIncompleteNote()} {
		if note != "" {
			fmt.Fprintf(cr.output, "Note: %s\n", note)
		}
	}
	fmt.Fprintln(cr.output)

	// Trends summary
	fmt.Fprintf(cr.output, "Complexity:    %s  %s\n", comp.Trends.Complexity.Icon(), comp.Trends.Complexity.String())
	fmt.Fprintf(cr.output, "Coverage:      %s  %s\n", comp.Trends.Coverage.Icon(), comp.Trends.Coverage.String())
	fmt.Fprintf(cr.output, "Issue Count:   %s  %s\n", comp.Trends.IssueCount.Icon(), comp.Trends.IssueCount.String())
	fmt.Fprintln(cr.output)

	// Key metrics table
	table := tablewriter.NewWriter(cr.output)
	table.SetHeader([]string{"Metric", "Previous", "Current", "Change"})
	table.SetBorder(false)

	table.Append([]string{
		"Files",
		formatNumber(comp.Deltas.TotalFiles.Previous),
		formatNumber(comp.Deltas.TotalFiles.Current),
		formatDelta(comp.Deltas.TotalFiles.Change, comp.Deltas.TotalFiles.Percent),
	})
	table.Append([]string{
		"Lines",
		formatNumber(comp.Deltas.TotalLines.Previous),
		formatNumber(comp.Deltas.TotalLines.Current),
		formatDelta(comp.Deltas.TotalLines.Change, comp.Deltas.TotalLines.Percent),
	})
	table.Append([]string{
		"Functions",
		formatNumber(comp.Deltas.TotalFunctions.Previous),
		formatNumber(comp.Deltas.TotalFunctions.Current),
		formatDelta(comp.Deltas.TotalFunctions.Change, comp.Deltas.TotalFunctions.Percent),
	})
	table.Append([]string{
		"Avg Complexity",
		fmt.Sprintf("%.2f", comp.Deltas.AvgComplexity.Previous),
		fmt.Sprintf("%.2f", comp.Deltas.AvgComplexity.Current),
		formatFloatDelta(comp.Deltas.AvgComplexity.Change, comp.Deltas.AvgComplexity.Percent),
	})
	table.Append([]string{
		"Avg Coverage",
		fmt.Sprintf("%.1f%%", comp.Deltas.AvgCoverage.Previous),
		fmt.Sprintf("%.1f%%", comp.Deltas.AvgCoverage.Current),
		formatFloatDelta(comp.Deltas.AvgCoverage.Change, comp.Deltas.AvgCoverage.Percent),
	})
	table.Append([]string{
		"Issues",
		formatNumber(comp.Deltas.IssueCount.Previous),
		formatNumber(comp.Deltas.IssueCount.Current),
		formatDelta(comp.Deltas.IssueCount.Change, comp.Deltas.IssueCount.Percent),
	})

	table.Render()
}

// printDetailedComparison prints detailed information about new and fixed issues
func (cr *ConsoleReporter) printDetailedComparison(comp *comparison.ComparisonResult) {
	// New Issues
	if len(comp.NewIssues) > 0 {
		fmt.Fprintln(cr.output, "NEW ISSUES")
		fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))
		fmt.Fprintf(cr.output, "Found %d new issue(s) since last analysis:\n\n", len(comp.NewIssues))

		table := tablewriter.NewWriter(cr.output)
		table.SetHeader([]string{"Severity", "Type", "File", "Line", "Function"})
		table.SetBorder(false)

		for _, issue := range comp.NewIssues {
			table.Append([]string{
				formatSeverity(issue.Severity),
				issue.Type,
				filepath.Base(issue.File),
				fmt.Sprintf("%d", issue.Line),
				truncateString(issue.Function, 30),
			})
		}

		table.Render()
		fmt.Fprintln(cr.output)
	}

	// Fixed Issues
	if len(comp.FixedIssues) > 0 {
		fmt.Fprintln(cr.output, "FIXED ISSUES")
		fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))
		fmt.Fprintf(cr.output, "Fixed %d issue(s) since last analysis:\n\n", len(comp.FixedIssues))

		table := tablewriter.NewWriter(cr.output)
		table.SetHeader([]string{"Severity", "Type", "File", "Line", "Function"})
		table.SetBorder(false)

		for _, issue := range comp.FixedIssues {
			table.Append([]string{
				formatSeverity(issue.Severity),
				issue.Type,
				filepath.Base(issue.File),
				fmt.Sprintf("%d", issue.Line),
				truncateString(issue.Function, 30),
			})
		}

		table.Render()
	}
}
