package reporter

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/olekukonko/tablewriter"
)

const (
	trendTimeLayout = "2006-01-02 15:04"
	noValue         = "-"
	shortCommitLen  = 7
	titleRuleWidth  = 60
	maxSubjectLen   = 50
)

// TrendFormats lists the formats that WriteTrends supports.
var TrendFormats = []string{"console", "json", "html", "csv"}

// ValidateTrendFormat returns an error when WriteTrends doesn't support format.
func ValidateTrendFormat(format string) error {
	if !slices.Contains(TrendFormats, format) {
		return problem.UnknownValue("--format", format, TrendFormats)
	}
	return nil
}

// WriteTrends writes the history of a project's metrics in one of TrendFormats.
func WriteTrends(w io.Writer, format string, h *comparison.History) error {
	if err := ValidateTrendFormat(format); err != nil {
		return err
	}
	write := map[string]func(io.Writer, *comparison.History) error{
		"console": writeTrendsConsole,
		"json":    writeTrendsJSON,
		"html":    writeTrendsHTML,
		"csv":     writeTrendsCSV,
	}[format]
	return write(w, h)
}

func writeTrendsJSON(w io.Writer, h *comparison.History) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(h)
}

// metricLabels names the metrics of a History for people.
var metricLabels = map[string]string{
	comparison.MetricComplexity: "Avg Complexity",
	comparison.MetricIssues:     "Issues",
	comparison.MetricCoverage:   "Coverage",
	comparison.MetricLines:      "Lines",
	comparison.MetricFunctions:  "Functions",
}

// writeTrendsConsole prints a table of the runs and one of the trends.
func writeTrendsConsole(w io.Writer, h *comparison.History) error {
	var out strings.Builder
	fmt.Fprintf(&out, "METRIC TRENDS\n%s\nProject: %s\n", strings.Repeat("-", titleRuleWidth), h.ProjectPath)
	for _, note := range h.Notes {
		fmt.Fprintf(&out, "Note: %s\n", note)
	}

	if len(h.Runs) > 0 {
		about := aboutRuns(h)
		header := append([]string{"Date", "Commit"}, about.columns...)
		for _, key := range comparison.MetricKeys() {
			header = append(header, metricLabels[key])
		}
		var rows [][]string
		for _, run := range h.Runs {
			row := append([]string{run.Timestamp.Format(trendTimeLayout), shortCommit(run.GitCommit)}, about.values(run)...)
			rows = append(rows, append(row, runValues(run)...))
		}
		fmt.Fprintf(&out, "\n%s, oldest first (%d):\n\n", about.title, len(h.Runs))
		writeTable(&out, header, rows)
	}

	if h.HasTrend() {
		var rows [][]string
		for _, key := range comparison.MetricKeys() {
			t := h.Trends[key]
			rows = append(rows, []string{
				metricLabels[key], formatMetric(key, t.First), formatMetric(key, t.Latest),
				formatTrendChange(key, t), t.Direction.Icon() + " " + t.Direction.String(),
			})
		}
		fmt.Fprintf(&out, "\nTrends, first to latest value (stable within %g%%):\n\n", h.StableThreshold)
		writeTable(&out, []string{"Metric", "First", "Latest", "Change", "Trend"}, rows)
	}

	writeRegressions(&out, h)

	_, err := io.WriteString(w, out.String())
	return err
}

// runsInfo is how a table shows the runs of a History besides their metrics.
type runsInfo struct {
	title   string
	columns []string
	values  func(comparison.Run) []string
}

// aboutRuns tells commits from stored runs.
func aboutRuns(h *comparison.History) runsInfo {
	if h.Source == comparison.SourceCommits {
		return runsInfo{"Commits", []string{"Author", "Subject"}, func(run comparison.Run) []string {
			return []string{orNoValue(run.Author), shorten(run.Subject)}
		}}
	}
	return runsInfo{"Stored runs", []string{"Branch"}, func(run comparison.Run) []string {
		return []string{orNoValue(run.GitBranch)}
	}}
}

// shorten cuts a text that would make a table too wide.
func shorten(s string) string {
	if runes := []rune(s); len(runes) > maxSubjectLen {
		s = string(runes[:maxSubjectLen-1]) + "…"
	}
	return orNoValue(s)
}

// writeRegressions prints the commits that made a metric worse.
func writeRegressions(out *strings.Builder, h *comparison.History) {
	if h.Source != comparison.SourceCommits || !h.HasTrend() {
		return
	}
	if len(h.Regressions) == 0 {
		fmt.Fprintf(out, "\nNo regressions: %s\n", noRegressions(h))
		return
	}
	fmt.Fprintf(out, "\nRegressions, more than %g%% worse than the commit before (%d):\n\n", h.StableThreshold, len(h.Regressions))
	var rows [][]string
	for _, r := range h.Regressions {
		rows = append(rows, []string{
			r.Timestamp.Format(trendTimeLayout), shortCommit(r.GitCommit), orNoValue(r.Author), shorten(r.Subject),
			regressionLabels[r.Metric], formatRegression(r),
		})
	}
	writeTable(out, []string{"Date", "Commit", "Author", "Subject", "Metric", "Change"}, rows)
}

func noRegressions(h *comparison.History) string {
	return fmt.Sprintf("no commit was found that made complexity or issues per 1,000 lines more than %g%% worse", h.StableThreshold)
}

// regressionLabels names the metrics that a Regression can be about.
var regressionLabels = map[string]string{
	comparison.MetricComplexity:   "Avg Complexity",
	comparison.MetricIssueDensity: "Issues per 1,000 lines",
}

// formatRegression formats a change as "4.22 → 4.50 (+6.6%)".
func formatRegression(r comparison.Regression) string {
	text := fmt.Sprintf("%.2f → %.2f", r.Before, r.After)
	if r.PercentChange != nil {
		text += fmt.Sprintf(" (+%.1f%%)", *r.PercentChange)
	}
	return text
}

func writeTable(w io.Writer, header []string, rows [][]string) {
	table := tablewriter.NewWriter(w)
	table.SetHeader(header)
	table.SetBorder(false)
	table.SetAutoWrapText(false)
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.AppendBulk(rows)
	table.Render()
}

// runValues formats the metrics of a run in display order. Coverage that
// covers only part of the project is marked with a star.
func runValues(run comparison.Run) []string {
	var values []string
	for _, key := range comparison.MetricKeys() {
		text := formatMetric(key, run.Metrics.Get(key))
		if key == comparison.MetricCoverage && run.CoverageIncomplete {
			text += "*"
		}
		values = append(values, text)
	}
	return values
}

// formatMetric formats a value of a metric, "-" when it is missing.
func formatMetric(key string, v *float64) string {
	text := noValue
	switch {
	case v == nil:
	case key == comparison.MetricComplexity:
		text = fmt.Sprintf("%.2f", *v)
	case key == comparison.MetricCoverage:
		text = fmt.Sprintf("%.1f%%", *v)
	default:
		text = formatNumber(int(*v))
	}
	return text
}

// formatTrendChange formats a change as "+1,200 (+10.0%)". A coverage change
// is in percentage points, and there is no percentage of a change from zero.
func formatTrendChange(key string, t comparison.MetricTrend) string {
	if t.Change == nil {
		return noValue
	}
	size := math.Abs(*t.Change)
	text := signOf(*t.Change) + strings.TrimSuffix(formatMetric(key, &size), "%")
	if key == comparison.MetricCoverage {
		text += " pts"
	}
	if t.PercentChange != nil {
		text += fmt.Sprintf(" (%s%.1f%%)", signOf(*t.PercentChange), math.Abs(*t.PercentChange))
	}
	return text
}

func signOf(v float64) string {
	switch {
	case v > 0:
		return "+"
	case v < 0:
		return "-"
	default:
		return ""
	}
}

func shortCommit(commit string) string {
	if len(commit) > shortCommitLen {
		commit = commit[:shortCommitLen]
	}
	return orNoValue(commit)
}

func orNoValue(s string) string {
	if s == "" {
		return noValue
	}
	return s
}
