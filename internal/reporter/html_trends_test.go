package reporter

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// trendResult is a run with the given complexity, and coverage unless it is negative.
func trendResult(complexity, coverage float64) *analyzer.AnalysisResult {
	r := &analyzer.AnalysisResult{
		ProjectPath: "/test/project", TotalLines: 1000, TotalFunctions: 10,
		Metrics: &analyzer.AggregateMetrics{AverageComplexity: complexity},
	}
	if coverage >= 0 {
		r.Coverage = &analyzer.CoverageReport{
			AverageCoverage: coverage,
			Packages:        []*analyzer.PackageCoverage{{PackagePath: "p", Coverage: coverage}},
		}
	}
	return r
}

// storeRuns saves results that were made the given number of days ago.
func storeRuns(t *testing.T, runs map[int]*analyzer.AnalysisResult) storage.Storage {
	t.Helper()
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	for daysAgo, result := range runs {
		require.NoError(t, store.Save(context.Background(), &storage.StoredReport{
			ID:          string(rune('a'+daysAgo%26)) + "bcdef-run",
			ProjectPath: result.ProjectPath,
			Timestamp:   time.Now().AddDate(0, 0, -daysAgo).Add(time.Hour),
			GitBranch:   "main",
			Result:      result,
		}))
	}
	return store
}

var testTrendSettings = TrendSettings{StableThreshold: 5, MaxComplexity: 10, MinCoverage: 50}

func renderWithTrends(t *testing.T, store storage.Storage, result *analyzer.AnalysisResult) string {
	t.Helper()
	var buf bytes.Buffer
	hr := NewHTMLReporter(&config.OutputConfig{Format: "html"}).WithStorage(store).WithTrendSettings(testTrendSettings)
	hr.output = &buf
	require.NoError(t, hr.Report(result, nil))
	return buf.String()
}

// period returns the period that covers the given number of days.
func period(t *testing.T, data *TrendChartData, days int) TrendPeriod {
	t.Helper()
	for _, p := range data.Periods {
		if p.Days == days {
			return p
		}
	}
	t.Fatalf("no period of %d days", days)
	return TrendPeriod{}
}

func TestBuildTrendChartData_MissingCoverageIsNotZero(t *testing.T) {
	store := storeRuns(t, map[int]*analyzer.AnalysisResult{3: trendResult(4, 60), 2: trendResult(4, -1)})
	data := buildTrendChartData(store, trendResult(4, 90), testTrendSettings)

	require.Len(t, data.Runs, 3)
	assert.Nil(t, data.Runs[1].Metrics.Coverage)
	assert.Equal(t, "↑ Improving", period(t, data, 0).Trends[comparison.MetricCoverage].Direction)
}

func TestBuildTrendChartData_EndsWithThisRun(t *testing.T) {
	store := storeRuns(t, map[int]*analyzer.AnalysisResult{1: trendResult(8, 60)})
	data := buildTrendChartData(store, trendResult(4, 60), testTrendSettings)

	require.Len(t, data.Runs, 2)
	assert.Equal(t, 4.0, *data.Runs[1].Metrics.AverageComplexity)
	trend := period(t, data, 0).Trends[comparison.MetricComplexity]
	assert.Equal(t, TrendSummary{Latest: "4.00", Direction: "↓ Improving", Class: "trend-improving", Change: "From 8.00: -4.00 (-50.0%)"}, trend)
}

func TestBuildTrendChartData_PeriodsHaveTheirOwnTrend(t *testing.T) {
	store := storeRuns(t, map[int]*analyzer.AnalysisResult{
		200: trendResult(2, -1), 60: trendResult(8, -1), 20: trendResult(4, -1), 5: trendResult(5, -1),
	})
	data := buildTrendChartData(store, trendResult(5, -1), testTrendSettings)

	got := make(map[int]string)
	first := make(map[int]int)
	for _, p := range data.Periods {
		got[p.Days], first[p.Days] = p.Trends[comparison.MetricComplexity].Direction, p.First
	}
	assert.Equal(t, map[int]string{0: "↑ Worsening", 90: "↓ Improving", 30: "↑ Worsening", 10: "→ Stable"}, got)
	assert.Equal(t, map[int]int{0: 0, 90: 1, 30: 2, 10: 3}, first)
}

func TestBuildTrendChartData_PeriodWithOneRun(t *testing.T) {
	store := storeRuns(t, map[int]*analyzer.AnalysisResult{20: trendResult(4, -1)})
	p := period(t, buildTrendChartData(store, trendResult(5, -1), testTrendSettings), 10)

	assert.Equal(t, "5.00", p.Trends[comparison.MetricComplexity].Latest)
	assert.Equal(t, "Not enough runs for a trend", p.Trends[comparison.MetricComplexity].Direction)
	assert.Equal(t, []string{"Only this run falls in the period. A trend needs at least 2."}, p.Notes)
}

func TestBuildTrendChartData_Thresholds(t *testing.T) {
	store := storeRuns(t, map[int]*analyzer.AnalysisResult{1: trendResult(4, 60)})
	data := buildTrendChartData(store, trendResult(4, 60), testTrendSettings)

	got := make(map[string]string)
	for _, m := range data.Metrics {
		if m.Threshold != nil {
			got[m.Key] = m.ThresholdLabel
		}
	}
	assert.Equal(t, map[string]string{
		comparison.MetricComplexity: "Limit for one function: 10",
		comparison.MetricCoverage:   "Minimum for a package: 50%",
	}, got)
}

// longHistory repeats one stored run as often as it is asked to.
type longHistory struct{ storage.Storage }

func (longHistory) List(_ context.Context, _ string, opts storage.ListOptions) ([]*storage.ReportMetadata, error) {
	list := make([]*storage.ReportMetadata, opts.Limit)
	for i := range list {
		list[i] = &storage.ReportMetadata{}
	}
	return list, nil
}

func (longHistory) GetByID(context.Context, string) (*storage.StoredReport, error) {
	return &storage.StoredReport{Timestamp: time.Now(), Result: trendResult(4, 60)}, nil
}

func TestBuildTrendChartData_SaysWhenOldRunsAreLeftOut(t *testing.T) {
	data := buildTrendChartData(longHistory{}, trendResult(4, 60), testTrendSettings)
	assert.Equal(t, "Latest 501 runs", data.Periods[0].Label)
}

func TestBuildTrendChartData_NothingToCompare(t *testing.T) {
	assert.Nil(t, buildTrendChartData(nil, trendResult(4, 60), testTrendSettings))
	assert.Nil(t, buildTrendChartData(storeRuns(t, nil), trendResult(4, 60), testTrendSettings))
}

// brokenStorage can't list its runs.
type brokenStorage struct{ storage.Storage }

func (brokenStorage) List(context.Context, string, storage.ListOptions) ([]*storage.ReportMetadata, error) {
	return nil, errors.New("disk on fire")
}

func TestHTMLReporter_SaysWhenRunsCannotBeRead(t *testing.T) {
	html := renderWithTrends(t, brokenStorage{}, trendResult(4, 60))
	assert.Contains(t, html, "The stored runs could not be read: failed to list stored runs: disk on fire")
	assert.NotContains(t, html, `id="trend-controls"`)
}

func TestHTMLReporter_TrendControls(t *testing.T) {
	store := storeRuns(t, map[int]*analyzer.AnalysisResult{1: trendResult(8, 60)})
	html := renderWithTrends(t, store, trendResult(4, 60))

	assert.Contains(t, openingTag(t, html, `id="trend-controls"`), " hidden", "the controls need JavaScript")
	for _, key := range comparison.MetricKeys() {
		assert.Contains(t, openingTag(t, html, `name="trend-metric" value="`+key+`"`), " checked", key)
		openingTag(t, html, `data-trend="`+key+`"`)
	}
	for _, option := range []string{`<option value="0">All runs</option>`, `<option value="10">Last 10 days</option>`} {
		assert.Contains(t, html, option)
	}
	assert.Contains(t, html, "↓ Improving", "the trend shows without JavaScript")
	assert.Contains(t, html, `id="trend-csv"`)
}

func TestHTMLReporter_NoTrendsWithoutStorage(t *testing.T) {
	assert.NotContains(t, renderDashboard(t, dashboardResult(), nil, false), `id="trends"`)
}

func TestTrendLogic(t *testing.T) {
	const data = `{
		metrics: [{key: 'coverage', decimals: 1, suffix: '%'}, {key: 'total_lines', decimals: 0, suffix: ''}],
		runs: [
			{timestamp: '2026-01-01T10:00:00Z', git_commit: 'abc', git_branch: 'main', preset: '', coverage_incomplete: false, metrics: {coverage: null, total_lines: 1200}},
			{timestamp: '2026-01-05T10:00:00Z', git_commit: 'def', git_branch: '=1+1,"x"', preset: 'strict', coverage_incomplete: true, metrics: {coverage: 61.25, total_lines: 1300}}
		]}`
	checkJS(t, htmlTrendsJS, []jsCase{
		{"CSV leaves a missing value empty, and quotes and disarms text", `trendCSV(` + data + `, 0, ['coverage', 'total_lines'])`,
			`"timestamp,git_commit,git_branch,preset,coverage_incomplete,coverage,total_lines\r\n` +
				`2026-01-01T10:00:00Z,abc,main,,false,,1200\r\n` +
				`2026-01-05T10:00:00Z,def,\"'=1+1,\"\"x\"\"\",strict,true,61.25,1300\r\n"`},
		{"CSV has the chosen period and metrics", `trendCSV(` + data + `, 1, ['total_lines']).split('\r\n')[1]`, `"2026-01-05T10:00:00Z,def,\"'=1+1,\"\"x\"\"\",strict,true,1300"`},

		{"points keep the gap", `trendPoints(` + data + `, 0, 'coverage').map(p => p.y)`, `[null,61.25]`},
		{"points are placed by date", `trendPoints(` + data + `, 0, 'coverage').map(p => p.x)`, `[1767261600000,1767607200000]`},

		{"a few runs all have a dot", `trendPointSizes([{y: 1}, {y: 2}])`, `[3,3]`},
		{"of many runs only a lone value has a dot", `trendPointSizes([{y: 1}, {y: null}, ...Array(60).fill({y: 2})]).slice(0, 4)`, `[2,0,0,0]`},

		{"percentage", `formatTrendValue({decimals: 1, suffix: '%'}, 61.25)`, `"61.3%"`},
		{"large number", `formatTrendValue({decimals: 0, suffix: ''}, 12345)`, `"12,345"`},

		{"value range has some room", `trendRange([{y: 10}, {y: null}, {y: 20}])`, `{"min":9,"max":21}`},
		{"value range includes the threshold", `trendRange([{y: 10}, {y: 20}], 30)`, `{"min":8,"max":32}`},
		{"value range never goes below zero", `trendRange([{y: 0}, {y: 0}])`, `{"min":0,"max":1}`},
		{"value range of nothing", `trendRange([{y: null}])`, `{"min":0,"max":1}`},

		{"ticks are at most 6 midnights", `(t => [t.length <= 6, t.every(x => new Date(x).getHours() === 0)])(trendTicks(Date.UTC(2026, 0, 1, 10), Date.UTC(2026, 2, 20)))`, `[true,true]`},
		{"ticks of one day are its times", `trendTicks(0, 5 * 3600000).length`, `6`},
		{"ticks of one moment", `trendTicks(5, 5)`, `[5]`},
	})
}
