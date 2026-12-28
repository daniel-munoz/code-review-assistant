package reporter

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
)

// htmlTrendsJS prepares the data of the trend charts. It never touches the
// page, so the tests can run it in Node.
//
//go:embed assets/html_trends.js
var htmlTrendsJS string

// htmlTrendsPageJS draws the charts with Chart.js and connects their controls.
//
//go:embed assets/html_trends_page.js
var htmlTrendsPageJS string

// trendsScript returns the JavaScript for the trend charts.
func trendsScript() template.JS {
	return template.JS("(function () {\n'use strict';\n" + htmlTrendsJS + htmlTrendsPageJS + "})();\n")
}

// complexityDecimals is how exact an average complexity is shown.
const complexityDecimals = 2

// maxChartRuns limits how many stored runs the charts read, since each one is
// a full report.
const maxChartRuns = 500

// trendPeriodDays are the choices of the period filter. 0 is all runs.
var trendPeriodDays = []int{0, 90, 30, 10}

// TrendSettings holds the settings that the trend charts show.
type TrendSettings struct {
	StableThreshold float64 // Percentage of change that is still stable
	MaxComplexity   int     // Limit for one function
	MinCoverage     float64 // Minimum for one package
}

// TrendChartData is the history of a project, ready for the trend charts.
type TrendChartData struct {
	Metrics []TrendMetric    `json:"metrics"`
	Runs    []comparison.Run `json:"runs"`    // Oldest first, ending with the run of this report
	Periods []TrendPeriod    `json:"periods"` // The first one is all runs
	Error   string           `json:"-"`       // Why the stored runs could not be read
}

// TrendMetric says how to show a metric.
type TrendMetric struct {
	Key            string   `json:"key"`
	Label          string   `json:"label"`
	Decimals       int      `json:"decimals"`
	Suffix         string   `json:"suffix"`
	Threshold      *float64 `json:"threshold"` // Nil when no setting limits the metric
	ThresholdLabel string   `json:"-"`
}

// TrendPeriod is one choice of the period filter.
type TrendPeriod struct {
	Days   int                     `json:"days"`
	Label  string                  `json:"-"`
	First  int                     `json:"first"` // Index of its first run
	Trends map[string]TrendSummary `json:"trends"`
	Notes  []string                `json:"notes"`
}

// TrendSummary is the trend of one metric in one period, as text.
type TrendSummary struct {
	Latest    string `json:"latest"`
	Direction string `json:"direction"`
	Class     string `json:"class"`
	Change    string `json:"change"`
}

// buildTrendChartData reads the stored runs of the project and adds the run of
// this report, which is not stored yet. It returns nil when there is no
// earlier run to compare with.
func buildTrendChartData(store storage.Storage, result *analyzer.AnalysisResult, settings TrendSettings) *TrendChartData {
	comparator := comparison.NewComparator(settings.StableThreshold)
	stored, err := comparator.History(context.Background(), store, result.ProjectPath, maxChartRuns)
	if err != nil {
		return &TrendChartData{Error: err.Error()}
	}
	if len(stored.Runs) == 0 {
		return nil
	}

	now := time.Now()
	info := git.ExtractInfo(result.ProjectPath)
	data := &TrendChartData{
		Metrics: trendMetrics(settings),
		Runs: append(stored.Runs, comparison.NewRun(&storage.StoredReport{
			Timestamp: now, GitCommit: info.Commit, GitBranch: info.Branch, Result: result,
		})),
	}
	for _, days := range trendPeriodDays {
		data.Periods = append(data.Periods, newTrendPeriod(comparator, data.Runs, days, now))
	}
	if len(stored.Runs) == maxChartRuns {
		data.Periods[0].Label = fmt.Sprintf("Latest %d runs", len(data.Runs))
	}
	return data
}

func trendMetrics(settings TrendSettings) []TrendMetric {
	metrics := make([]TrendMetric, 0, len(comparison.MetricKeys()))
	for _, key := range comparison.MetricKeys() {
		m := TrendMetric{Key: key, Label: metricLabels[key]}
		switch key {
		case comparison.MetricComplexity:
			limit := float64(settings.MaxComplexity)
			m.Decimals, m.Threshold = complexityDecimals, &limit
			m.ThresholdLabel = fmt.Sprintf("Limit for one function: %g", limit)
		case comparison.MetricCoverage:
			m.Decimals, m.Suffix, m.Threshold = 1, "%", &settings.MinCoverage
			m.ThresholdLabel = fmt.Sprintf("Minimum for a package: %g%%", settings.MinCoverage)
		}
		metrics = append(metrics, m)
	}
	return metrics
}

// newTrendPeriod works out the trends of the runs in the days before now.
func newTrendPeriod(comparator *comparison.Comparator, runs []comparison.Run, days int, now time.Time) TrendPeriod {
	period := TrendPeriod{Days: days, Label: "All runs", Trends: make(map[string]TrendSummary)}
	if days > 0 {
		period.Label = fmt.Sprintf("Last %d days", days)
		start := now.AddDate(0, 0, -days)
		for runs[period.First].Timestamp.Before(start) {
			period.First++ // Stops at the run of this report, which is from now
		}
	}

	history := comparator.NewHistory("", runs[period.First:])
	period.Notes = history.Notes
	if !history.HasTrend() {
		period.Notes = []string{"Only this run falls in the period. A trend needs at least 2."}
	}
	for key, trend := range history.Trends {
		period.Trends[key] = newTrendSummary(key, trend)
	}
	return period
}

func newTrendSummary(key string, t comparison.MetricTrend) TrendSummary {
	summary := TrendSummary{Latest: formatMetric(key, t.Latest), Direction: "Not enough runs for a trend"}
	if t.Change == nil {
		return summary
	}
	arrow := "→"
	switch {
	case t.Direction == comparison.TrendStable:
	case *t.Change > 0:
		arrow = "↑"
	default:
		arrow = "↓"
	}
	name := t.Direction.String()
	summary.Direction = arrow + " " + name[:1] + strings.ToLower(name[1:])
	summary.Class = trendClass(t.Direction)
	summary.Change = fmt.Sprintf("From %s: %s", formatMetric(key, t.First), formatTrendChange(key, t))
	return summary
}
