package comparison

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const historyProject = "/work/project"

// noCoverage marks a run made with coverage off.
const noCoverage = -1

// result builds a run's result with the given metrics.
func result(complexity float64, issues int, cov float64, lines, functions int) *analyzer.AnalysisResult {
	r := &analyzer.AnalysisResult{
		TotalLines:     lines,
		TotalFunctions: functions,
		Metrics:        &analyzer.AggregateMetrics{AverageComplexity: complexity},
		Issues:         make([]*analyzer.Issue, issues),
	}
	for i := range r.Issues {
		r.Issues[i] = &analyzer.Issue{Type: "large_file"}
	}
	if cov != noCoverage {
		r.Coverage = &analyzer.CoverageReport{
			AverageCoverage: cov,
			Packages:        []*analyzer.PackageCoverage{{PackagePath: "p", Coverage: cov}},
		}
	}
	return r
}

// history stores results one hour apart, oldest first, and reads the last n.
func history(t *testing.T, store storage.Storage, n int, results ...*analyzer.AnalysisResult) *History {
	t.Helper()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, r := range results {
		require.NoError(t, store.Save(context.Background(), &storage.StoredReport{
			ID:          string(rune('a'+i)) + "-run",
			ProjectPath: historyProject,
			Timestamp:   start.Add(time.Duration(i) * time.Hour),
			GitCommit:   "commit-" + string(rune('a'+i)),
			GitBranch:   "main",
			Result:      r,
		}))
	}
	h, err := NewComparator(5).History(context.Background(), store, historyProject, n)
	require.NoError(t, err)
	return h
}

func fileStore(t *testing.T) storage.Storage {
	t.Helper()
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	return store
}

func TestHistory_LastRunsOldestFirst(t *testing.T) {
	sqlite, err := storage.NewSQLiteStorage(filepath.Join(t.TempDir(), "history.db"))
	require.NoError(t, err)
	t.Cleanup(func() { sqlite.Close() })

	for name, store := range map[string]storage.Storage{"file": fileStore(t), "sqlite": sqlite} {
		t.Run(name, func(t *testing.T) {
			h := history(t, store, 2,
				result(9, 9, 10, 100, 10), result(4, 8, 50, 200, 20), result(3, 8, noCoverage, 400, 21))

			require.Len(t, h.Runs, 2)
			assert.Equal(t, "commit-b", h.Runs[0].GitCommit)
			assert.Equal(t, "commit-c", h.Runs[1].GitCommit)
			assert.Equal(t, "main", h.Runs[1].GitBranch)
			assert.Equal(t, 50.0, *h.Runs[0].Metrics.Coverage)
			assert.Nil(t, h.Runs[1].Metrics.Coverage)
			assert.Equal(t, 21.0, *h.Runs[1].Metrics.TotalFunctions)
			assert.Equal(t, TrendImproving, h.Trends[MetricComplexity].Direction)
			assert.Equal(t, TrendStable, h.Trends[MetricIssues].Direction)
			assert.Equal(t, TrendUnknown, h.Trends[MetricCoverage].Direction)
			assert.Equal(t, TrendIncreasing, h.Trends[MetricLines].Direction)
			assert.Equal(t, TrendStable, h.Trends[MetricFunctions].Direction, "exactly 5% is stable")
		})
	}
}

func TestHistory_SparseCoverage(t *testing.T) {
	const n = noCoverage
	tests := []struct {
		name      string
		coverage  []float64
		direction TrendDirection
		runs      int
		change    float64
	}{
		{"every run", []float64{50, 60, 70}, TrendImproving, 3, 20},
		{"gap in the middle", []float64{50, n, 40}, TrendWorsening, 2, -10},
		{"gaps at both ends", []float64{n, 50, 51, n}, TrendStable, 2, 1},
		{"measured zero is a value", []float64{0, n, 30}, TrendImproving, 2, 30},
		{"one value", []float64{n, 50, n}, TrendUnknown, 1, 0},
		{"no values", []float64{n, n}, TrendUnknown, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var results []*analyzer.AnalysisResult
			for _, c := range tt.coverage {
				results = append(results, result(3, 1, c, 100, 10))
			}
			trend := history(t, fileStore(t), 10, results...).Trends[MetricCoverage]
			assert.Equal(t, tt.direction, trend.Direction)
			assert.Equal(t, tt.runs, trend.Runs)
			if tt.direction == TrendUnknown {
				assert.Nil(t, trend.Change)
				return
			}
			require.NotNil(t, trend.Change)
			assert.InDelta(t, tt.change, *trend.Change, 1e-9)
		})
	}
}

// A percentage can't be taken of zero, but the direction is still known.
func TestHistory_FromZeroHasNoPercentage(t *testing.T) {
	trend := history(t, fileStore(t), 10, result(3, 0, 50, 100, 10), result(3, 4, 50, 100, 10)).Trends[MetricIssues]
	assert.Equal(t, TrendWorsening, trend.Direction)
	assert.Nil(t, trend.PercentChange)
}

// These results hold a zero that nobody measured.
func TestHistory_UnmeasuredValuesAreMissing(t *testing.T) {
	allFailed := result(3, 1, 0, 100, 10)
	allFailed.Coverage.Packages = []*analyzer.PackageCoverage{{Error: "build failed"}, {Skipped: true}}

	h := history(t, fileStore(t), 10, allFailed, result(0, 0, noCoverage, 100, 0), nil)

	require.Len(t, h.Runs, 3)
	assert.Nil(t, h.Runs[0].Metrics.Coverage, "no package was measured")
	assert.Nil(t, h.Runs[1].Metrics.AverageComplexity, "no functions to average")
	assert.Equal(t, RunMetrics{}, h.Runs[2].Metrics, "no result was stored")
}

func TestHistory_Notes(t *testing.T) {
	strict, partial := result(3, 1, 50, 100, 10), result(3, 1, 50, 100, 10)
	strict.Preset = "strict"
	partial.Coverage.Incomplete = &coverage.Incomplete{}
	plain := result(3, 1, 50, 100, 10)

	tests := []struct {
		name    string
		results []*analyzer.AnalysisResult
		want    []string
	}{
		{"no runs", nil, []string{"no stored runs for " + historyProject}},
		{"one run", []*analyzer.AnalysisResult{plain}, []string{"only 1 stored run for " + historyProject}},
		{"nothing to say", []*analyzer.AnalysisResult{plain, plain}, nil},
		{"different presets", []*analyzer.AnalysisResult{plain, strict, plain}, []string{"different presets (none, strict)"}},
		{"incomplete coverage", []*analyzer.AnalysisResult{plain, partial}, []string{"coverage is incomplete in 1 run"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := history(t, fileStore(t), 10, tt.results...)
			require.Len(t, h.Notes, len(tt.want))
			for i, want := range tt.want {
				assert.Contains(t, h.Notes[i], want)
			}
		})
	}
}

// The JSON is a documented format: missing values are null, never left out or 0.
func TestHistory_JSON(t *testing.T) {
	h := history(t, fileStore(t), 10, result(4, 2, noCoverage, 100, 10), result(2, 2, 50, 100, 10))
	data, err := json.Marshal(h)
	require.NoError(t, err)

	assert.JSONEq(t, `{
	  "project_path": "/work/project",
	  "stable_threshold": 5,
	  "runs": [
	    {"id": "a-run", "timestamp": "2026-01-01T00:00:00Z", "git_commit": "commit-a", "git_branch": "main", "preset": "",
	     "coverage_incomplete": false,
	     "metrics": {"average_complexity": 4, "issue_count": 2, "coverage": null, "total_lines": 100, "total_functions": 10}},
	    {"id": "b-run", "timestamp": "2026-01-01T01:00:00Z", "git_commit": "commit-b", "git_branch": "main", "preset": "",
	     "coverage_incomplete": false,
	     "metrics": {"average_complexity": 2, "issue_count": 2, "coverage": 50, "total_lines": 100, "total_functions": 10}}
	  ],
	  "trends": {
	    "average_complexity": {"direction": "improving", "runs": 2, "first": 4, "latest": 2, "change": -2, "percent_change": -50},
	    "issue_count": {"direction": "stable", "runs": 2, "first": 2, "latest": 2, "change": 0, "percent_change": 0},
	    "coverage": {"direction": "unknown", "runs": 1, "first": 50, "latest": 50, "change": null, "percent_change": null},
	    "total_lines": {"direction": "stable", "runs": 2, "first": 100, "latest": 100, "change": 0, "percent_change": 0},
	    "total_functions": {"direction": "stable", "runs": 2, "first": 10, "latest": 10, "change": 0, "percent_change": 0}
	  },
	  "notes": []
	}`, string(data))

	empty, err := json.Marshal(history(t, fileStore(t), 10))
	require.NoError(t, err)
	assert.Contains(t, string(empty), `"runs":[]`)
}

func TestCoverageMeasured_OnlyATotal(t *testing.T) {
	report := &analyzer.CoverageReport{Packages: []*analyzer.PackageCoverage{{PackagePath: coverage.Total, Coverage: 40}}}
	assert.False(t, coverageMeasured(report), "the average of no package is 0")
}
