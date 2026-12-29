package reporter

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func projectPart(language, displayName string, files ...string) analyzer.LanguageResult {
	r := &analyzer.AnalysisResult{Metrics: &analyzer.AggregateMetrics{AverageComplexity: 2}}
	for _, path := range files {
		metrics := &parser.FileMetrics{FilePath: path, TotalLines: 50, CodeLines: 40, Functions: []*parser.FunctionMetrics{{Name: "f", Complexity: 2}}}
		r.Files = append(r.Files, &analyzer.FileAnalysis{Path: path, Metrics: metrics})
		r.Issues = append(r.Issues, &analyzer.Issue{Type: "too_many_returns", Severity: "warning", File: path, Line: 1, Message: "Too many in " + path})
		r.TotalFiles, r.TotalLines, r.TotalFunctions = r.TotalFiles+1, r.TotalLines+50, r.TotalFunctions+1
		r.Metrics.LargestFiles = append(r.Metrics.LargestFiles, &analyzer.FileSize{Path: path, Lines: 50})
	}
	return analyzer.LanguageResult{Language: language, DisplayName: displayName, Result: r}
}

// monorepoResult has two Go projects that share common.go, and a Python one
// with coverage.
func monorepoResult() *analyzer.AnalysisResult {
	python := projectPart("python", "Python", "tool/t.py")
	python.Result.Coverage = &analyzer.CoverageReport{AverageCoverage: 80, Packages: []*analyzer.PackageCoverage{{PackagePath: "t", Coverage: 80}}}
	return analyzer.CombineProjects("/repo", []analyzer.ProjectResult{
		{Name: "services/api", Path: "services/api", Languages: []analyzer.LanguageResult{projectPart("go", "Go", "services/api/a.go", "common.go")}},
		{Name: "billing", Path: "billing", Languages: []analyzer.LanguageResult{projectPart("go", "Go", "billing/b.go", "common.go")}},
		{Name: "tool", Path: "tool", Languages: []analyzer.LanguageResult{python}},
	})
}

// goProjects has one language.
func goProjects() *analyzer.AnalysisResult {
	return analyzer.CombineProjects("/repo", []analyzer.ProjectResult{
		{Name: "a", Path: "a", Languages: []analyzer.LanguageResult{projectPart("go", "Go", "a/a.go")}},
		{Name: "b", Path: "b", Languages: []analyzer.LanguageResult{projectPart("go", "Go", "b/b.go")}},
	})
}

func TestProjectTable(t *testing.T) {
	tables := breakdowns(monorepoResult())

	require.Len(t, tables, 2)
	assert.Equal(t, "Projects", tables[0].Title)
	assert.Equal(t, []string{"Project", "Languages", "Files", "Lines", "Functions", "Avg Complexity", "Coverage", "Issues"}, tables[0].Columns)
	assert.Equal(t, [][]string{
		{"services/api", "Go", "2", "100", "2", "2.0", "-", "2"},
		{"billing", "Go", "2", "100", "2", "2.0", "-", "2"},
		{"tool", "Python", "1", "50", "1", "2.0", "80.0%", "1"},
		{"Total", "", "4", "200", "4", "2.0", "80.0%", "4"},
	}, tables[0].Rows)
	assert.Equal(t, "Languages", tables[1].Title)
	assert.Len(t, breakdowns(goProjects()), 1, "one language is no table")
}

func TestGroupIssues_ByProject(t *testing.T) {
	var titles []string
	for _, group := range groupIssues(monorepoResult()) {
		titles = append(titles, group.Title)
	}
	assert.Equal(t, []string{"services/api (1)", "billing (1)", "tool (1)", "services/api, billing (1)"}, titles)
}

func TestMarkdownAndConsole_Projects(t *testing.T) {
	var buf bytes.Buffer
	mr := NewMarkdownReporter(&config.OutputConfig{})
	mr.output = &buf
	require.NoError(t, mr.Report(monorepoResult(), nil))
	assert.Contains(t, buf.String(), "## Projects\n\n| Project | Languages | Files |")
	assert.Contains(t, buf.String(), "### services/api, billing (1)")
	assert.Equal(t, 1, strings.Count(buf.String(), "Too many in common.go"))

	console := captureStdout(t, func() {
		require.NoError(t, NewConsoleReporter(&config.OutputConfig{}).Report(monorepoResult(), nil))
	})
	assert.Regexp(t, `(?m)^PROJECTS$`, console)
	assert.Regexp(t, `tool\s+Python\s+1\s+50\s+1\s+2\.0\s+80\.0%\s+1`, console)
}

func TestHTMLReporter_ProjectMenu(t *testing.T) {
	html := renderDashboard(t, monorepoResult(), nil, true)

	menu := regexp.MustCompile(`(?s)<select id="project-menu".*?</select>`).FindString(html)
	assert.Contains(t, menu, `<option value="">All projects</option>`)
	assert.Contains(t, menu, `<option value="services/api">services/api</option>`)
	tabs := regexp.MustCompile(`data-language-tab="([^"]*)"`).FindAllStringSubmatch(html, -1)
	assert.Len(t, tabs, 3, "All, Go and Python, but no projects")

	assert.Contains(t, html, `<div class="view" data-view="project:billing" hidden>`)
	assert.Contains(t, html, "No coverage results for billing.")
	assert.Contains(t, openingTag(t, html, `data-file="common.go"`), `data-projects="[&#34;services/api&#34;,&#34;billing&#34;]"`)
	assert.Contains(t, openingTag(t, html, `data-text="tool/t.py"`), `data-projects="[&#34;tool&#34;]"`)
	assert.Contains(t, html, `<details class="section" id="projects" open>`)
	assert.Contains(t, html, `services/api, billing · Go · `)
	assert.Equal(t, strings.Count(html, "<div"), strings.Count(html, "</div>"))

	m := regexp.MustCompile(`const chartData = (.*);\n`).FindStringSubmatch(html)
	require.NotNil(t, m)
	var data ChartData
	require.NoError(t, json.Unmarshal([]byte(m[1]), &data))
	assert.Len(t, data.Views, 5)
	assert.Equal(t, 2, data.Views["project:billing"].Treemap.Root.Total.Files)
}

func TestHTMLReporter_ProjectsOfOneLanguageHaveNoTabs(t *testing.T) {
	html := renderDashboard(t, goProjects(), nil, true)

	assert.NotContains(t, html, `data-language-tab="`)
	assert.Contains(t, html, `<select id="project-menu"`)
	assert.NotContains(t, html, `id="languages"`)

	assert.NotContains(t, renderDashboard(t, polyglotResult(), nil, true), `<select id="project-menu"`)
}

func TestJSONAndSARIF_Projects(t *testing.T) {
	out := render(t, "json", monorepoResult(), nil)
	assert.Contains(t, out, `"projects":["services/api","billing"]`)
	sarif := render(t, "sarif", monorepoResult(), nil)
	assert.Equal(t, 1, strings.Count(sarif, "Too many in common.go"), "SARIF has each issue once")
}
