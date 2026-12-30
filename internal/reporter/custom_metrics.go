package reporter

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/formula"
)

// notAvailable is shown in place of a value that can't be calculated.
const notAvailable = "n/a"

// perProject is the title of the column with the names of projects.
const perProject = "Project"

// customMetric is a custom metric as reports show it.
type customMetric struct {
	Name, Description, Formula string

	Title string      // The name and what there is a value for: "risk (per file)"
	Limit string      // When a value is an issue: "Reported above 30 (warning)"
	Per   string      // Title of the column with the names: "File"
	Total *metricRow  // The value of the whole project, if it is only one
	Rows  []metricRow // The worst values, otherwise
	Note  string      // What is left out, or why there is no value
}

// metricRow is the value for a file, a package or a project.
type metricRow struct {
	Name     string // Empty for the whole project
	Number   float64
	Value    string // The number for people
	Severity string // Set if the value is an issue
}

// newCustomMetrics prepares the metrics for a report.
func newCustomMetrics(metrics []*analyzer.CustomMetric) []customMetric {
	shown := make([]customMetric, 0, len(metrics))
	for _, metric := range metrics {
		shown = append(shown, newCustomMetric(metric))
	}
	return shown
}

func newCustomMetric(metric *analyzer.CustomMetric) customMetric {
	shown := customMetric{Name: metric.Name, Description: metric.Description, Formula: metric.Formula, Limit: describeLimit(metric)}
	rows := rowsOf(metric)
	missing := len(metric.Values) - len(rows)

	single := metric.Level == string(formula.Project) && len(metric.Values) == 1 && len(metric.Values[0].Projects) == 0
	if single {
		shown.Title = metric.Name + " (project)"
	} else {
		shown.Title = fmt.Sprintf("%s (per %s)", metric.Name, metric.Level)
		shown.Per = strings.ToUpper(metric.Level[:1]) + metric.Level[1:]
	}
	switch {
	case len(rows) == 0:
		shown.Note = notAvailable + ": " + whyMissing(metric)
	case single:
		shown.Total = &rows[0]
	default:
		shown.Rows = rows[:min(len(rows), constants.TopMetricValuesLimit)]
		shown.Note = describeRest(len(rows)-len(shown.Rows), missing, metric.Level)
	}
	return shown
}

// rowsOf returns the values that there are, the worst first.
func rowsOf(metric *analyzer.CustomMetric) []metricRow {
	var rows []metricRow
	for _, value := range metric.Values {
		if value.Value == nil {
			continue
		}
		row := metricRow{Name: value.Path, Number: *value.Value, Value: formatMetricValue(*value.Value, metric.Threshold)}
		if row.Name == "" {
			row.Name = joinNames(value.Projects)
		}
		if metric.Flags(row.Number) {
			row.Severity = metric.Severity
		}
		rows = append(rows, row)
	}
	slices.SortStableFunc(rows, func(a, b metricRow) int {
		if metric.FlagsBelow() {
			return cmp.Compare(a.Number, b.Number)
		}
		return cmp.Compare(b.Number, a.Number)
	})
	return rows
}

func describeLimit(metric *analyzer.CustomMetric) string {
	if metric.Threshold == nil {
		return ""
	}
	return fmt.Sprintf("Reported %s %s (%s)", metric.FlagWhen, formatMetricValue(*metric.Threshold, nil), metric.Severity)
}

func whyMissing(metric *analyzer.CustomMetric) string {
	switch {
	case len(metric.Values) == 0:
		return "there is nothing to calculate it for"
	case len(metric.NotMeasured) > 0:
		return "this run did not measure " + strings.Join(metric.NotMeasured, " and ")
	}
	return "a number that the formula needs is missing, or it divides by zero"
}

// describeRest says how many values a list leaves out, and how many are missing.
func describeRest(more, missing int, level string) string {
	var notes []string
	if more > 0 {
		notes = append(notes, fmt.Sprintf("And %s more.", formatNumber(more)))
	}
	if missing > 0 {
		if missing > 1 {
			level += "s"
		}
		notes = append(notes, fmt.Sprintf("No value for %s %s.", formatNumber(missing), level))
	}
	return strings.Join(notes, " ")
}

// formatMetricValue rounds a value for people. A value that would then look like the
// threshold keeps its decimals.
func formatMetricValue(value float64, threshold *float64) string {
	text := roundMetric(value)
	if threshold != nil && value != *threshold && sameNumber(text, roundMetric(*threshold)) {
		return strconv.FormatFloat(value, 'g', -1, float64Bits)
	}
	return text
}

// sameNumber reports whether two rounded values look the same: 30 and 30.0 do.
func sameNumber(a, b string) bool { return strings.TrimSuffix(a, ".0") == strings.TrimSuffix(b, ".0") }

func roundMetric(value float64) string {
	const (
		smallDigits = 2 // For a value between -1 and 1
		tooLong     = 1e15
	)
	size := math.Abs(value)
	switch {
	case size >= tooLong:
		return strconv.FormatFloat(value, 'g', -1, float64Bits)
	case size < 1:
		return strconv.FormatFloat(value, 'g', smallDigits, float64Bits)
	}
	text := formatFloat(size)
	if size == math.Trunc(size) {
		text = strconv.FormatFloat(size, 'f', 0, float64Bits)
	}
	whole, decimals, _ := strings.Cut(text, ".")
	number, err := strconv.Atoi(whole)
	if err != nil {
		return text
	}
	text = formatNumber(number)
	if decimals != "" {
		text += "." + decimals
	}
	if value < 0 {
		text = "-" + text
	}
	return text
}

// issueNumbers returns the value and the threshold of an issue for people.
func issueNumbers(issue *analyzer.Issue) (value, threshold string) {
	if issue.ExactValue != nil && issue.ExactThreshold != nil {
		return formatMetricValue(*issue.ExactValue, issue.ExactThreshold), formatMetricValue(*issue.ExactThreshold, nil)
	}
	return strconv.Itoa(issue.Value), strconv.Itoa(issue.Threshold)
}

func (cr *ConsoleReporter) printCustomMetrics(metrics []*analyzer.CustomMetric) {
	if len(metrics) == 0 {
		return
	}
	fmt.Fprintln(cr.output, "CUSTOM METRICS")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))
	for i, metric := range newCustomMetrics(metrics) {
		if i > 0 {
			fmt.Fprintln(cr.output)
		}
		fmt.Fprintf(cr.output, "%s: %s\n", metric.Title, metric.Description)
		if metric.Limit != "" {
			fmt.Fprintln(cr.output, metric.Limit)
		}
		if metric.Total != nil {
			fmt.Fprintln(cr.output, metric.Total.Value)
		}
		if len(metric.Rows) > 0 {
			cr.printPlainTable(metric.table())
		}
		if metric.Note != "" {
			fmt.Fprintln(cr.output, metric.Note)
		}
	}
	fmt.Fprintln(cr.output)
}

// table returns the rows for the console.
func (m customMetric) table() [][]string {
	rows := make([][]string, 0, len(m.Rows))
	for i, row := range m.Rows {
		name := row.Name
		if m.Per != perProject {
			name = formatPath(name)
		}
		rows = append(rows, []string{fmt.Sprintf("%d.", i+1), row.Value, name})
	}
	return rows
}

func (mr *MarkdownReporter) writeCustomMetrics(metrics []*analyzer.CustomMetric) {
	if len(metrics) == 0 {
		return
	}
	fmt.Fprintf(mr.output, "## Custom Metrics\n\n")
	for _, metric := range newCustomMetrics(metrics) {
		fmt.Fprintf(mr.output, "### %s\n\n%s\n\nFormula: `%s`.", metric.Title, metric.Description, metric.Formula)
		if metric.Limit != "" {
			fmt.Fprintf(mr.output, " %s.", metric.Limit)
		}
		fmt.Fprintf(mr.output, "\n\n")
		if metric.Total != nil {
			fmt.Fprintf(mr.output, "%s**%s**\n\n", metric.Total.icon(), metric.Total.Value)
		}
		mr.writeMetricRows(metric)
		if metric.Note != "" {
			fmt.Fprintf(mr.output, "%s\n\n", metric.Note)
		}
	}
}

func (mr *MarkdownReporter) writeMetricRows(metric customMetric) {
	if len(metric.Rows) == 0 {
		return
	}
	fmt.Fprintf(mr.output, "| Rank | Value | %s |\n|------|-------|%s|\n", metric.Per, strings.Repeat("-", len(metric.Per)+len("  ")))
	for i, row := range metric.Rows {
		name := "`" + row.Name + "`"
		if metric.Per == perProject {
			name = row.Name
		}
		fmt.Fprintf(mr.output, "| %d | %s%s | %s |\n", i+1, row.icon(), row.Value, name)
	}
	fmt.Fprintf(mr.output, "\n")
}

// icon marks a value that is an issue in Markdown, which has no colors.
func (r metricRow) icon() string {
	if r.Severity == "" {
		return ""
	}
	return severityIcon(r.Severity) + " "
}

// customMetricCards are the metrics with one value for the project.
func customMetricCards(data *TemplateData) []StatCard {
	var cards []StatCard
	for _, metric := range data.CustomMetrics {
		if metric.Total == nil {
			continue
		}
		card := StatCard{Label: metric.Name, Value: metric.Total.Value, Secondary: metric.Description, Tone: severityTones[metric.Total.Severity]}
		if metric.Total.Severity != "" {
			card = detectorCard(data, card, metric.Name)
		}
		cards = append(cards, card)
	}
	return cards
}

var severityTones = map[string]string{"error": "danger", "warning": "warning", "info": "primary"}
