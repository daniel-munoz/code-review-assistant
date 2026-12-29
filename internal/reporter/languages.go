package reporter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
)

// languageColumns are the columns of languageRows.
var languageColumns = []string{"Language", "Files", "Lines", "Functions", "Avg Complexity", "Coverage", "Issues"}

// notMeasured fills a cell without a value.
const notMeasured = "-"

// languageRows returns a row for each language of the run and one for the
// total, or nil if the run was not over several languages.
func languageRows(result *analyzer.AnalysisResult) [][]string {
	if result.Languages == nil {
		return nil
	}
	rows := make([][]string, 0, len(result.Languages)+1)
	for _, l := range result.Languages {
		covered := notMeasured
		if part := result.ForLanguage(l.Language); part.Coverage != nil {
			covered = formatAverageCoverage(part.Coverage)
		}
		rows = append(rows, languageRow(l.DisplayName, l.TotalFiles, l.TotalLines, l.TotalFunctions, l.Metrics, covered, l.IssueCount))
	}
	covered := notMeasured
	if result.Coverage != nil {
		covered = formatAverageCoverage(result.Coverage)
	}
	return append(rows, languageRow("Total", result.TotalFiles, result.TotalLines, result.TotalFunctions, result.Metrics, covered, len(result.Issues)))
}

func languageRow(name string, files, lines, functions int, metrics *analyzer.AggregateMetrics, covered string, issues int) []string {
	return []string{name, formatNumber(files), formatNumber(lines), formatNumber(functions),
		fmt.Sprintf("%.1f", metrics.AverageComplexity), covered, formatNumber(issues)}
}

// issueGroup holds the issues of one language, under a title such as "Go (3)".
type issueGroup struct {
	Title  string // Empty if the run was not over several languages
	Issues []*analyzer.Issue
}

// groupIssues splits the issues by language, leaving out languages without any.
func groupIssues(result *analyzer.AnalysisResult) []issueGroup {
	if result.Languages == nil {
		return []issueGroup{{Issues: result.Issues}}
	}
	var groups []issueGroup
	for _, l := range result.Languages {
		if issues := result.ForLanguage(l.Language).Issues; len(issues) > 0 {
			groups = append(groups, issueGroup{Title: fmt.Sprintf("%s (%d)", l.DisplayName, len(issues)), Issues: issues})
		}
	}
	return groups
}

// sortValue is what a cell of languageRows sorts by: the number without its
// formatting, nothing if it was not measured, or the text as it is.
func sortValue(cell string) string {
	if cell == notMeasured {
		return ""
	}
	first, _, _ := strings.Cut(cell, " ") // "80.0% (INCOMPLETE ..."
	number := strings.TrimSuffix(strings.ReplaceAll(first, ",", ""), "%")
	if _, err := strconv.ParseFloat(number, 64); err != nil {
		return cell
	}
	return number
}
