package reporter

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
)

// breakdown is a table with a row for each language or project of a run and one
// for the total.
type breakdown struct {
	Title   string // "Languages" or "Projects"
	Columns []string
	Rows    [][]string
}

// ID is the ID of the table's section in the HTML report.
func (b breakdown) ID() string { return strings.ToLower(b.Title) }

// Icon goes in front of the title in the HTML report.
func (b breakdown) Icon() string {
	if b.Title == "Projects" {
		return "🗂️"
	}
	return "🌐"
}

// Parts returns the rows without the total.
func (b breakdown) Parts() [][]string { return b.Rows[:len(b.Rows)-1] }

// Total returns the last row.
func (b breakdown) Total() []string { return b.Rows[len(b.Rows)-1] }

// breakdowns returns the tables of a run over several languages or projects.
// In a run over projects, a single language is not worth a table.
func breakdowns(result *analyzer.AnalysisResult) []breakdown {
	var tables []breakdown
	if result.Projects != nil {
		tables = append(tables, projectTable(result))
	}
	if result.Languages != nil && (result.Projects == nil || len(result.Languages) > 1) {
		tables = append(tables, languageTable(result))
	}
	return tables
}

// notMeasured fills a cell without a value.
const notMeasured = "-"

// float64Bits is the size that strconv takes for a float64.
const float64Bits = 64

func languageTable(result *analyzer.AnalysisResult) breakdown {
	table := breakdown{Title: "Languages", Columns: append([]string{"Language"}, summaryColumns...)}
	for _, l := range result.Languages {
		table.Rows = append(table.Rows, summaryRow(l.DisplayName, &l.Summary))
	}
	table.Rows = append(table.Rows, totalRow(result))
	return table
}

func projectTable(result *analyzer.AnalysisResult) breakdown {
	names := map[string]string{}
	for _, l := range result.Languages {
		names[l.Language] = l.DisplayName
	}
	table := breakdown{Title: "Projects", Columns: append([]string{"Project", "Languages"}, summaryColumns...)}
	for _, p := range result.Projects {
		languages := make([]string, 0, len(p.Languages))
		for _, l := range p.Languages {
			languages = append(languages, names[l])
		}
		table.Rows = append(table.Rows, summaryRow(p.Name, &p.Summary, strings.Join(languages, ", ")))
	}
	total := totalRow(result)
	table.Rows = append(table.Rows, append([]string{total[0], ""}, total[1:]...))
	return table
}

var summaryColumns = []string{"Files", "Lines", "Functions", "Avg Complexity", "Coverage", "Issues"}

// summaryRow puts the name and the other texts before the numbers.
func summaryRow(name string, s *analyzer.Summary, texts ...string) []string {
	covered := notMeasured
	if c := s.Coverage; c != nil {
		covered = formatAverageCoverage(&analyzer.CoverageReport{AverageCoverage: c.AverageCoverage, Incomplete: c.Incomplete})
	}
	row := append([]string{name}, texts...)
	return append(row, formatNumber(s.TotalFiles), formatNumber(s.TotalLines), formatNumber(s.TotalFunctions),
		fmt.Sprintf("%.1f", s.Metrics.AverageComplexity), covered, formatNumber(s.IssueCount))
}

func totalRow(result *analyzer.AnalysisResult) []string {
	total := analyzer.Summary{
		TotalFiles:     result.TotalFiles,
		TotalLines:     result.TotalLines,
		TotalFunctions: result.TotalFunctions,
		IssueCount:     len(result.Issues),
		Metrics:        result.Metrics,
	}
	if c := result.Coverage; c != nil {
		total.Coverage = &analyzer.CoverageSummary{AverageCoverage: c.AverageCoverage, Incomplete: c.Incomplete}
	}
	return summaryRow("Total", &total)
}

// issueGroup holds the issues of one language or project, under a title such
// as "Go (3)".
type issueGroup struct {
	Title  string // Empty if the run was not over several of them
	Issues []*analyzer.Issue
}

// groupIssues splits the issues by project or else by language, leaving out
// those without any. Every issue is in one group: the ones in files that
// projects share have a group under the names of them all.
func groupIssues(result *analyzer.AnalysisResult) []issueGroup {
	switch {
	case result.Projects != nil:
		return groupBy(result.Issues, projectOrder(result), func(i *analyzer.Issue) string { return strings.Join(i.Projects, ", ") })
	case result.Languages != nil:
		const several = "Several languages" // A custom metric of a package can be over more than one
		names := map[string]string{"": several}
		var order []string
		for _, l := range result.Languages {
			names[l.Language] = l.DisplayName
			order = append(order, l.DisplayName)
		}
		return groupBy(result.Issues, order, func(i *analyzer.Issue) string { return names[i.Language] })
	}
	return []issueGroup{{Issues: result.Issues}}
}

func projectOrder(result *analyzer.AnalysisResult) []string {
	names := make([]string, 0, len(result.Projects))
	for _, p := range result.Projects {
		names = append(names, p.Name)
	}
	return names
}

// groupBy puts the groups named in order first, and then the others by name.
func groupBy(issues []*analyzer.Issue, order []string, nameOf func(*analyzer.Issue) string) []issueGroup {
	byName := map[string][]*analyzer.Issue{}
	for _, issue := range issues {
		name := nameOf(issue)
		byName[name] = append(byName[name], issue)
	}
	var shared []string
	for name := range byName {
		if !slices.Contains(order, name) {
			shared = append(shared, name)
		}
	}
	slices.Sort(shared)

	var groups []issueGroup
	for _, name := range slices.Concat(order, shared) {
		if of := byName[name]; len(of) > 0 {
			groups = append(groups, issueGroup{Title: fmt.Sprintf("%s (%d)", name, len(of)), Issues: of})
		}
	}
	return groups
}

// sortValue is what a cell of a breakdown sorts by: the number without its
// formatting, nothing if it was not measured, or the text as it is.
func sortValue(cell string) string {
	if cell == notMeasured {
		return ""
	}
	first, _, _ := strings.Cut(cell, " ") // "80.0% (INCOMPLETE ..."
	number := strings.TrimSuffix(strings.ReplaceAll(first, ",", ""), "%")
	if _, err := strconv.ParseFloat(number, float64Bits); err != nil {
		return cell
	}
	return number
}
