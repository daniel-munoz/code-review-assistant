package reporter

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/olekukonko/tablewriter"
)

const (
	trendTimeLayout = "2006-01-02 15:04"
	noValue         = "-"
	shortCommitLen  = 7
	titleRuleWidth  = 60
)

// TrendFormats lists the formats that WriteTrends supports.
var TrendFormats = []string{"console", "json", "html"}

// ValidateTrendFormat returns an error when WriteTrends doesn't support format.
func ValidateTrendFormat(format string) error {
	if !slices.Contains(TrendFormats, format) {
		return fmt.Errorf("unsupported trends format: %s (supported: %s)", format, strings.Join(TrendFormats, ", "))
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
		header := []string{"Date", "Commit", "Branch"}
		for _, key := range comparison.MetricKeys() {
			header = append(header, metricLabels[key])
		}
		var rows [][]string
		for _, run := range h.Runs {
			rows = append(rows, append([]string{
				run.Timestamp.Format(trendTimeLayout), shortCommit(run.GitCommit), orNoValue(run.GitBranch),
			}, runValues(run)...))
		}
		fmt.Fprintf(&out, "\nStored runs, oldest first (%d):\n\n", len(h.Runs))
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

	_, err := io.WriteString(w, out.String())
	return err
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
