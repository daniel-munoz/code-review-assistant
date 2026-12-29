package reporter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func number(v float64) *float64 { return &v }

func TestFormatMetricValue(t *testing.T) {
	tests := []struct {
		value     float64
		threshold *float64
		want      string
	}{
		{0, nil, "0"},
		{1234567, nil, "1,234,567"},
		{-3, nil, "-3"},
		{31.36, nil, "31.4"},
		{-31.36, nil, "-31.4"},
		{12345.67, nil, "12,345.7"},
		{0.558, nil, "0.56"},
		{0.3, nil, "0.3"},
		{0.0012345, nil, "0.0012"},
		{1e20, nil, "1e+20"},
		{30.01, number(30), "30.01"},
		{84.96, number(85), "84.96"},
		{30.04, number(30.02), "30.04"},
		{30, number(30), "30"},
		{31.36, number(30), "31.4"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, formatMetricValue(tt.value, tt.threshold), "%v", tt.value)
	}
}

// measuredResult has a metric of 12 files, one of packages where low is bad, one
// of the project and one without values.
func measuredResult(t *testing.T) *analyzer.AnalysisResult {
	t.Helper()
	result := scoredResult(t, scoredFile("web/app.go", 100))
	files := &analyzer.CustomMetric{
		Name: "risk", Description: "Complexity | untested", Formula: "sum(complexity) * 2", Level: "file",
		Threshold: number(30), FlagWhen: "above", Severity: "warning",
	}
	for i := range 12 {
		files.Values = append(files.Values, &analyzer.MetricValue{Path: fmt.Sprintf("web/f%02d.go", i), Value: number(float64(i) + 20.36)})
	}
	files.Values = append(files.Values, &analyzer.MetricValue{Path: "web/none.go"})
	result.CustomMetrics = []*analyzer.CustomMetric{
		files,
		{
			Name: "index", Description: "Average index", Formula: "maintainability", Level: "package", Threshold: number(85), FlagWhen: "below", Severity: "info",
			Values: []*analyzer.MetricValue{{Path: "web", Value: number(90)}, {Path: "api", Value: number(80.5)}},
		},
		{Name: "share", Description: "Complex functions", Formula: "count(complexity > 10) / functions", Level: "project", Values: []*analyzer.MetricValue{{Value: number(0.558)}}},
		{Name: "covered", Description: "Coverage", Formula: "coverage", Level: "project", NotMeasured: []string{"commits", "coverage"}, Values: []*analyzer.MetricValue{{}}},
	}
	result.Issues = append(result.Issues,
		&analyzer.Issue{Severity: "warning", Type: "risk", File: "web/f11.go", Message: "risk is too high: Complexity", Value: 31, Threshold: 30, ExactValue: number(31.36), ExactThreshold: number(30)},
		&analyzer.Issue{Severity: "info", Type: "index", Message: "index of package api is too low", Value: 0, Threshold: 0, ExactValue: number(0.25), ExactThreshold: number(0.5)},
	)
	return result
}

func TestConsoleReporter_CustomMetrics(t *testing.T) {
	out := render(t, "console", measuredResult(t), nil)
	_, section, found := strings.Cut(out, "\nCUSTOM METRICS\n")
	require.True(t, found, out)
	assert.Contains(t, section, "\nrisk (per file): Complexity | untested\nReported above 30 (warning)\n")
	assert.Regexp(t, `(?m)^\s*1\.\s+31\.4\s+web/f11\.go\s*$`, section, "the highest first")
	assert.Regexp(t, `(?m)^\s*10\.\s+22\.4\s+web/f02\.go\s*$`, section)
	assert.NotContains(t, section, "web/f01.go", "only the 10 worst")
	assert.Contains(t, section, "\nAnd 2 more. No value for 1 file.\n")
	assert.Contains(t, section, "\nindex (per package): Average index\nReported below 85 (info)\n")
	assert.Regexp(t, `(?m)^\s*1\.\s+80\.5\s+api\s*$`, section, "the lowest first")
	assert.Contains(t, section, "\nshare (project): Complex functions\n0.56\n")
	assert.Contains(t, section, "\ncovered (project): Coverage\nn/a: this run did not measure commits and coverage\n")

	assert.Contains(t, out, "Value: 31.4 (threshold: 30)")
	assert.Contains(t, out, "Value: 0.25 (threshold: 0.5)")
	assert.NotContains(t, render(t, "console", scoredResult(t, scoredFile("a.go", 100)), nil), "CUSTOM METRICS")
}

func TestMarkdownReporter_CustomMetrics(t *testing.T) {
	out := render(t, "markdown", measuredResult(t), nil)
	assert.Contains(t, out, "## Custom Metrics\n\n### risk (per file)\n\nComplexity | untested\n\nFormula: `sum(complexity) * 2`. Reported above 30 (warning).\n\n"+
		"| Rank | Value | File |\n|------|-------|------|\n| 1 | ⚠️ 31.4 | `web/f11.go` |\n| 2 | ⚠️ 30.4 | `web/f10.go` |\n| 3 | 29.4 | `web/f09.go` |\n")
	assert.Contains(t, out, "\nAnd 2 more. No value for 1 file.\n\n")
	assert.Contains(t, out, "| Rank | Value | Package |\n|------|-------|---------|\n| 1 | ℹ️ 80.5 | `api` |\n| 2 | 90 | `web` |\n")
	assert.Contains(t, out, "Formula: `count(complexity > 10) / functions`.\n\n**0.56**\n\n")
	assert.Contains(t, out, "n/a: this run did not measure commits and coverage\n\n")
	assert.Contains(t, out, "  - **Value:** 31.4 (threshold: 30)\n")
}

func TestHTMLReporter_CustomMetrics(t *testing.T) {
	page := renderDashboard(t, measuredResult(t), nil, false)
	_, section, found := strings.Cut(page, `id="custom-metrics"`)
	require.True(t, found)
	section, _, _ = strings.Cut(section, "<footer>")
	assert.Contains(t, section, "sum(complexity) * 2")
	assert.Contains(t, section, "Reported above 30 (warning)")
	assert.Contains(t, section, `data-sort="31.36"`)
	assert.Contains(t, section, "<code>web/f11.go</code>")
	assert.NotContains(t, section, "web/f01.go")
	assert.Contains(t, section, "And 2 more. No value for 1 file.")
	assert.Regexp(t, `(?s)stat-label">share<.*stat-value">0\.56<`, section, "the project has a card")
	assert.Contains(t, section, "this run did not measure commits and coverage")
	assert.Contains(t, page, "31.4 (threshold: 30)")
	assert.Contains(t, page, "0.25 (threshold: 0.5)")
	assert.NotContains(t, renderDashboard(t, dashboardResult(), nil, false), `id="custom-metrics"`)
}

func TestReporters_CustomMetricsOfProjects(t *testing.T) {
	result := measuredResult(t)
	result.CustomMetrics = []*analyzer.CustomMetric{{
		Name: "size", Description: "Lines", Formula: "loc", Level: "project",
		Values: []*analyzer.MetricValue{{Projects: []string{"api"}, Value: number(10)}, {Projects: []string{"web"}, Value: number(20)}},
	}}
	assert.Regexp(t, `size \(per project\): Lines\n\s*1\.\s+20\s+web\s*\n\s*2\.\s+10\s+api`, render(t, "console", result, nil))
	assert.Contains(t, render(t, "markdown", result, nil), "| Rank | Value | Project |\n|------|-------|---------|\n| 1 | 20 | web |\n")
}

func TestReporters_CustomMetricWithoutValues(t *testing.T) {
	result := measuredResult(t)
	result.CustomMetrics = []*analyzer.CustomMetric{{Name: "ratio", Description: "Ratio", Formula: "1 / functions", Level: "file", Values: []*analyzer.MetricValue{{Path: "a.go"}, {Path: "b.go"}}}}
	for _, format := range []string{"console", "markdown", "html"} {
		assert.Contains(t, render(t, format, result, nil), "n/a: a number that the formula needs is missing, or it divides by zero", format)
	}
}

func TestJSONReporter_CustomMetrics(t *testing.T) {
	var doc struct {
		Result map[string]any `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, "json", measuredResult(t), nil)), &doc))
	metrics := doc.Result["custom_metrics"].([]any)
	require.Len(t, metrics, 4)
	values := metrics[0].(map[string]any)["values"].([]any)
	assert.Equal(t, map[string]any{"path": "web/f00.go", "value": 20.36}, values[0])
	assert.Equal(t, map[string]any{"path": "web/none.go", "value": nil}, values[12])
}

func TestSARIFReporter_CustomMetrics(t *testing.T) {
	out := render(t, "sarif", measuredResult(t), nil)
	assert.Contains(t, out, `risk is too high: Complexity (31.4 \u003e 30)`)
	assert.NotContains(t, out, "index of package api", "no file to annotate")
	low := &analyzer.Issue{Message: "docs is too low", ExactValue: number(0.25), ExactThreshold: number(0.5)}
	assert.Equal(t, "docs is too low (0.25 < 0.5)", sarifMessageText(low))
}

func TestReporters_IssueOfSeveralLanguages(t *testing.T) {
	result := measuredResult(t)
	result.Languages = []*analyzer.LanguageSummary{{Language: "go", DisplayName: "Go", Summary: analyzer.Summary{Metrics: &analyzer.AggregateMetrics{}}}}
	result.Files[0].Language = "go"
	result.Issues = result.Issues[len(result.Issues)-1:]
	assert.Contains(t, render(t, "markdown", result, nil), "### Several languages (1)\n")
	assert.Contains(t, render(t, "html", result, nil), `<span class="issue-detector">index</span>`)
}
