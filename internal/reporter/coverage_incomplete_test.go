package reporter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// coverageResult is a result with 100% average coverage. Unless incomplete is
// nil, that number comes from a partial run.
func coverageResult(incomplete *coverage.Incomplete) *analyzer.AnalysisResult {
	res := emptyDiffResult()
	res.Coverage = &analyzer.CoverageReport{
		Packages:        []*analyzer.PackageCoverage{{PackagePath: "com.example.client", Coverage: 100}},
		AverageCoverage: 100,
		Incomplete:      incomplete,
	}
	return res
}

func missingServer() *coverage.Incomplete {
	return &coverage.Incomplete{
		Reason: "the Gradle run failed", ModulesReported: 1, ModulesExpected: 2,
		MissingModules: []coverage.MissingModule{{Name: "server", Reason: "no new report (Gradle task :server:test failed)"}},
	}
}

// render returns what the reporter for format writes.
func render(t *testing.T, format string, res *analyzer.AnalysisResult, comp *comparison.ComparisonResult) string {
	t.Helper()
	cfg := &config.OutputConfig{Format: format}
	if format == "console" {
		return captureStdout(t, func() { require.NoError(t, NewConsoleReporter(cfg).Report(res, comp)) })
	}
	cfg.OutputFile = filepath.Join(t.TempDir(), "report")
	r, err := NewReporter(cfg)
	require.NoError(t, err)
	require.NoError(t, r.Report(res, comp))
	data, err := os.ReadFile(cfg.OutputFile)
	require.NoError(t, err)
	return string(data)
}

func TestReporters_MarkIncompleteCoverage(t *testing.T) {
	for _, format := range []string{"console", "markdown", "html"} {
		t.Run(format, func(t *testing.T) {
			out := render(t, format, coverageResult(missingServer()), nil)
			assert.Contains(t, out, "100.0% (INCOMPLETE — 1 of 2 modules reported)")
			assert.Contains(t, out, "server")
			assert.Contains(t, out, "no new report (Gradle task :server:test failed)")

			out = render(t, format, coverageResult(nil), nil)
			assert.Contains(t, out, "100.0%")
			assert.NotContains(t, out, "INCOMPLETE")
			assert.NotContains(t, out, "ncomplete")
		})
	}
}

func TestConsole_RepeatsIncompleteCoverageAtTheEnd(t *testing.T) {
	out := render(t, "console", coverageResult(missingServer()), nil)
	assert.Contains(t, out, "Coverage is incomplete: 1 of 2 modules reported.\nAnalysis complete.\n")
}

func TestJSON_RecordsIncompleteCoverage(t *testing.T) {
	var doc struct {
		Result struct {
			Coverage map[string]json.RawMessage `json:"coverage"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, "json", coverageResult(missingServer()), nil)), &doc))
	assert.JSONEq(t, `{
		"reason": "the Gradle run failed", "modules_reported": 1, "modules_expected": 2,
		"missing_modules": [{"name": "server", "reason": "no new report (Gradle task :server:test failed)"}]
	}`, string(doc.Result.Coverage["incomplete"]))

	doc.Result.Coverage = nil
	require.NoError(t, json.Unmarshal([]byte(render(t, "json", coverageResult(nil), nil)), &doc))
	assert.NotContains(t, doc.Result.Coverage, "incomplete")
}

func TestReporters_ComparisonNotesIncompleteCoverage(t *testing.T) {
	compare := func(prev, cur *coverage.Incomplete) *comparison.ComparisonResult {
		return comparison.NewComparator(5).Compare(coverageResult(cur), coverageResult(prev), time.Now())
	}
	for _, format := range []string{"console", "markdown", "html"} {
		t.Run(format, func(t *testing.T) {
			comp := compare(missingServer(), nil)
			assert.Contains(t, render(t, format, comp.Current, comp), "coverage is incomplete in the previous run")

			comp = compare(nil, nil)
			assert.NotContains(t, render(t, format, comp.Current, comp), "coverage is incomplete")
		})
	}
}
