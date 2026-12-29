package reporter

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// polyglotResult has Go with coverage and dependencies, and Python without.
func polyglotResult() *analyzer.AnalysisResult {
	golang := dashboardResult()
	golang.TotalFiles, golang.TotalLines = 1, 1200 // As in Files
	golang.Dependencies.CircularDependencies = []*analyzer.CircularDependency{{Cycle: []string{"a", "b", "a"}}}
	golang.Dependencies.Graph = &dependencies.Graph{Nodes: []dependencies.GraphNode{{ID: "a", Name: "a", Label: "a", Kind: dependencies.KindInternal}}}
	python := &analyzer.AnalysisResult{
		TotalFiles: 1, TotalLines: 50, TotalCodeLines: 40, TotalFunctions: 1,
		Files: []*analyzer.FileAnalysis{{Path: "tool.py",
			Metrics: &parser.FileMetrics{FilePath: "tool.py", TotalLines: 50, Functions: []*parser.FunctionMetrics{{Name: "tag", Complexity: 2, Lines: 9}}}}},
		Metrics: &analyzer.AggregateMetrics{AverageComplexity: 2,
			LargestFiles:         []*analyzer.FileSize{{Path: "tool.py", Lines: 50}},
			MostComplexFunctions: []*analyzer.FunctionInfo{{File: "tool.py", Function: "tag", Complexity: 2, Lines: 9}}},
		Issues: []*analyzer.Issue{{Type: "too_many_returns", Severity: "error", File: "tool.py", Line: 1, Message: "Too many returns"}},
	}
	return analyzer.CombineLanguages("/test/project", []analyzer.LanguageResult{
		{Language: "go", DisplayName: "Go", Result: golang},
		{Language: "python", DisplayName: "Python", Result: python},
	})
}

func TestLanguageRows(t *testing.T) {
	tables := breakdowns(polyglotResult())
	require.Len(t, tables, 1)
	assert.Equal(t, "Languages", tables[0].Title)
	assert.Equal(t, [][]string{
		{"Go", "1", "1,200", "1", "0.0", "40.0%", "4"},
		{"Python", "1", "50", "1", "2.0", "-", "1"},
		{"Total", "2", "1,250", "2", "7.0", "40.0%", "5"},
	}, tables[0].Rows)
	assert.Empty(t, breakdowns(dashboardResult()))
}

func TestMarkdownReporter_Languages(t *testing.T) {
	render := func(result *analyzer.AnalysisResult) string {
		var buf bytes.Buffer
		mr := NewMarkdownReporter(&config.OutputConfig{})
		mr.output = &buf
		require.NoError(t, mr.Report(result, nil))
		return buf.String()
	}

	report := render(polyglotResult())
	assert.Contains(t, report, "## Languages\n\n| Language | Files | Lines | Functions | Avg Complexity | Coverage | Issues |\n")
	assert.Contains(t, report, "| Python | 1 | 50 | 1 | 2.0 | - | 1 |\n| **Total** |")
	golang, python := strings.Index(report, "### Go (4)"), strings.Index(report, "### Python (1)")
	require.Positive(t, golang)
	assert.Greater(t, python, golang)
	assert.Greater(t, strings.Index(report, "Too many returns"), python, "grouped by language, even an error")
	assert.Less(t, strings.Index(report, "internal/a is at 40%"), python)

	single := render(dashboardResult())
	assert.NotContains(t, single, "## Languages")
	assert.NotContains(t, single, "### Go")
}

func TestConsoleReporter_Languages(t *testing.T) {
	report := captureStdout(t, func() {
		require.NoError(t, NewConsoleReporter(&config.OutputConfig{}).Report(polyglotResult(), nil))
	})

	assert.Regexp(t, `(?m)^LANGUAGES$`, report)
	assert.Regexp(t, `Python\s+1\s+50\s+1\s+2\.0\s+-\s+1`, report)
	assert.Greater(t, strings.Index(report, "Too many returns"), strings.Index(report, "Python (1)"))
}

func TestHTMLReporter_LanguageTabs(t *testing.T) {
	html := renderDashboard(t, polyglotResult(), nil, true)

	tabs := regexp.MustCompile(`<button[^>]*data-language-tab="([^"]*)"[^>]*>([^<]*)`).FindAllStringSubmatch(html, -1)
	require.Len(t, tabs, 3)
	assert.Equal(t, []string{"", "All"}, tabs[0][1:])
	assert.Equal(t, []string{"python", "Python"}, tabs[2][1:])

	assert.Contains(t, openingTag(t, html, `data-file="tool.py"`), `data-language="python"`)
	assert.Contains(t, openingTag(t, html, `data-text="tool.py"`), `data-language="python"`)
	assert.Contains(t, html, `<div class="view" data-view="python" hidden>`)
	assert.NotContains(t, openingTag(t, html, `data-view=""`), "hidden", "without JavaScript the report shows all languages")
	assert.Contains(t, html, "No coverage results for Python.")
	assert.Equal(t, strings.Count(html, "<div"), strings.Count(html, "</div>"))

	ids := regexp.MustCompile(`\sid="([^"]+)"`).FindAllStringSubmatch(html, -1)
	seen := map[string]bool{}
	for _, id := range ids {
		assert.False(t, seen[id[1]], "id %s is not unique", id[1])
		seen[id[1]] = true
	}
}

func TestHTMLReporter_SingleLanguageHasNoTabs(t *testing.T) {
	html := renderDashboard(t, dashboardResult(), nil, true)

	assert.NotContains(t, html, `data-language-tab="`)
	assert.NotContains(t, html, `data-language="`)
	assert.NotContains(t, html, `id="languages"`)
	assert.Equal(t, 1, strings.Count(html, `<div class="stat-label">Total Files</div>`))
}

func TestHTMLReporter_ChartDataPerLanguage(t *testing.T) {
	html := renderDashboard(t, polyglotResult(), nil, false)

	m := regexp.MustCompile(`const chartData = (.*);\n`).FindStringSubmatch(html)
	require.NotNil(t, m)
	var data ChartData
	require.NoError(t, json.Unmarshal([]byte(m[1]), &data))
	require.Len(t, data.Views, 2)
	assert.Equal(t, 2, data.Treemap.Root.Total.Files)
	assert.Equal(t, 1, data.Views["python"].Treemap.Root.Total.Files)
	assert.Nil(t, data.Views["python"].CoverageBreakdown)
	assert.Nil(t, data.Views["python"].DependencyGraph)
	assert.NotNil(t, data.Views["go"].DependencyGraph)
}

func TestHTMLReporter_LanguageCardsLinkToWhatTheLanguageHas(t *testing.T) {
	html := renderDashboard(t, polyglotResult(), nil, true)

	for _, m := range regexp.MustCompile(`class="stat-card[^>]*href="#([^"]+)"`).FindAllStringSubmatch(html, -1) {
		assert.Contains(t, html, `id="`+m[1]+`"`)
	}
}
