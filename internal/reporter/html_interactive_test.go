package reporter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dashboardResult has something to show in every section of the dashboard.
func dashboardResult() *analyzer.AnalysisResult {
	return &analyzer.AnalysisResult{
		ProjectPath: "/test/project", TotalFiles: 2, TotalLines: 1300, TotalCodeLines: 1000, TotalFunctions: 1,
		Files: []*analyzer.FileAnalysis{{
			Path:    "internal/big.go",
			Metrics: &parser.FileMetrics{TotalLines: 1200, Functions: []*parser.FunctionMetrics{{Name: "Run", Complexity: 12}}},
		}},
		Metrics: &analyzer.AggregateMetrics{
			LargestFiles:         []*analyzer.FileSize{{Path: "internal/big.go", Lines: 1200}},
			MostComplexFunctions: []*analyzer.FunctionInfo{{File: "internal/big.go", Function: "Run", Lines: 80, Complexity: 12}},
		},
		Coverage: &analyzer.CoverageReport{
			AverageCoverage: 40, LowCoverageCount: 1,
			Packages: []*analyzer.PackageCoverage{{PackagePath: "internal/a", Coverage: 40}, {PackagePath: "internal/b", Skipped: true}},
		},
		Dependencies: &analyzer.DependencyReport{
			TotalPackages: 1, HighImportCount: 1, DeclaredDependencies: []string{"flask"},
			Packages: []*analyzer.PackageDependencies{{PackageName: "internal/a", TotalImports: 3}},
		},
		Issues: []*analyzer.Issue{
			{Type: "high_complexity", Severity: "error", File: "internal/big.go", Line: 7, Function: "Run", Message: "Too complex"},
			{Type: "magic_number", Severity: "info", File: "cmd/root.go", Line: 3, Message: "Magic number 42"},
			{Type: "magic_number", Severity: "info", File: "cmd/root.go", Line: 9, Message: "Magic number 43"},
			{Type: "low_coverage", Severity: "warning", Message: "internal/a is at 40%"},
		},
	}
}

func renderDashboard(t *testing.T, result *analyzer.AnalysisResult, comp *comparison.ComparisonResult, verbose bool) string {
	t.Helper()
	var buf bytes.Buffer
	hr := NewHTMLReporter(&config.OutputConfig{Format: "html", Verbose: verbose})
	hr.output = &buf
	require.NoError(t, hr.Report(result, comp))
	return buf.String()
}

// openingTag returns the first tag that contains the given text.
func openingTag(t *testing.T, html, text string) string {
	t.Helper()
	tag := regexp.MustCompile(`<[a-z][^<>]*` + regexp.QuoteMeta(text) + `[^<>]*>`).FindString(html)
	require.NotEmpty(t, tag, "no tag contains %s", text)
	return tag
}

// statCardTag returns the opening tag of the stat card with the given label.
func statCardTag(t *testing.T, html, label string) string {
	t.Helper()
	m := regexp.MustCompile(`(<(?:a|div) class="stat-card[^>]*>)\s*<div class="stat-label">` + regexp.QuoteMeta(label) + `</div>`).FindStringSubmatch(html)
	require.NotNil(t, m, "no stat card is labeled %s", label)
	return m[1]
}

func TestHTMLReporter_SectionsAreNativelyCollapsible(t *testing.T) {
	html := renderDashboard(t, dashboardResult(), &comparison.ComparisonResult{Deltas: &comparison.MetricDeltas{}, Trends: &comparison.Trends{}}, true)

	for _, id := range []string{"comparison", "summary", "aggregate-metrics", "coverage", "dependencies", "issues", "visualizations", "largest-files", "complex-functions"} {
		tag := openingTag(t, html, `id="`+id+`"`)
		assert.True(t, strings.HasPrefix(tag, "<details"), "%s should be a details element: %s", id, tag)
		assert.Contains(t, tag, " open", "%s should start open", id)
	}
	assert.Equal(t, strings.Count(html, "<details"), strings.Count(html, "</details>"))
	assert.Equal(t, strings.Count(html, "<div"), strings.Count(html, "</div>"))
}

func TestHTMLReporter_IssuesCarryFilterFields(t *testing.T) {
	html := renderDashboard(t, dashboardResult(), nil, false)

	tag := openingTag(t, html, `data-file="internal/big.go"`)
	assert.Contains(t, tag, `data-severity="error"`)
	assert.Contains(t, tag, `data-detector="high_complexity"`)
	assert.Contains(t, html, `<span class="issue-detector">Magic Number</span>`)
}

func TestHTMLReporter_DetectorOptionsAreSortedAndCounted(t *testing.T) {
	html := renderDashboard(t, dashboardResult(), nil, false)

	options := regexp.MustCompile(`<option value="([^"]*)">([^<]*)</option>`).FindAllStringSubmatch(html, -1)
	got := make([]string, 0, len(options))
	for _, o := range options {
		got = append(got, o[1]+"|"+o[2])
	}
	assert.Equal(t, []string{
		"|All detectors",
		"high_complexity|High Complexity (1)",
		"low_coverage|Low Coverage (1)",
		"magic_number|Magic Number (2)",
	}, got)
}

func TestHTMLReporter_ControlsAreHiddenWithoutJavaScript(t *testing.T) {
	html := renderDashboard(t, dashboardResult(), nil, false)

	for _, id := range []string{"toolbar", "issue-filters"} {
		assert.Contains(t, openingTag(t, html, `id="`+id+`"`), " hidden", id)
	}
	assert.Contains(t, html, "<noscript>")
}

func TestHTMLReporter_StatCardsLinkToDetails(t *testing.T) {
	html := renderDashboard(t, dashboardResult(), nil, true)

	links := map[string][]string{
		"Total Files":           {`href="#largest-files"`},
		"Total Functions":       {`href="#complex-functions"`},
		"Avg Complexity":        {`href="#complex-functions"`},
		"Average Coverage":      {`href="#coverage-packages"`},
		"Below Threshold":       {`href="#issues"`, `data-detector="low_coverage"`},
		"Declared Dependencies": {`href="#declared-dependencies"`},
		"Errors":                {`href="#issues"`, `data-severity="error"`},
		"Total Packages":        {`href="#coverage-packages"`},
	}
	for label, want := range links {
		for _, attr := range want {
			assert.Contains(t, statCardTag(t, html, label), attr, label)
		}
	}
	// The report counts packages with many imports but has no such issue, so
	// a filtered link would land on an empty list.
	assert.NotContains(t, statCardTag(t, html, "High Import Count"), "data-detector")
}

func TestHTMLReporter_StatCardLinksAlwaysHaveATarget(t *testing.T) {
	bare := &analyzer.AnalysisResult{ProjectPath: "/p", TotalFiles: 1, Metrics: &analyzer.AggregateMetrics{}}
	noIssues := dashboardResult()
	noIssues.Issues = nil

	for name, result := range map[string]*analyzer.AnalysisResult{"full": dashboardResult(), "bare": bare, "no issues": noIssues} {
		for _, verbose := range []bool{true, false} {
			html := renderDashboard(t, result, nil, verbose)
			for _, m := range regexp.MustCompile(`href="#([^"]*)"`).FindAllStringSubmatch(html, -1) {
				assert.Contains(t, html, `id="`+m[1]+`"`, "%s, verbose=%v", name, verbose)
			}
		}
	}
}

func TestHTMLReporter_ReportWithoutMetrics(t *testing.T) {
	html := renderDashboard(t, &analyzer.AnalysisResult{ProjectPath: "/p"}, nil, false)
	assert.Contains(t, html, "</html>")
}

func TestHTMLReporter_TablesSortByRawValues(t *testing.T) {
	html := renderDashboard(t, dashboardResult(), &comparison.ComparisonResult{Deltas: &comparison.MetricDeltas{}, Trends: &comparison.Trends{}}, true)

	assert.Equal(t, strings.Count(html, "<table"), strings.Count(html, "<table data-sortable"))
	assert.Contains(t, html, `<td data-sort="1200">1,200</td>`)
	assert.Contains(t, html, `<td data-sort="40">`)
	assert.Contains(t, html, `<td data-sort="">`, "a package without coverage has no sort value")
}

func TestHTMLReporter_InteractiveScriptRunsBeforeCDNScripts(t *testing.T) {
	html := renderDashboard(t, dashboardResult(), nil, false)

	own := strings.Index(html, "function parseFilterHash(")
	cdn := strings.Index(html, `<script src="https://`)
	require.Positive(t, own)
	assert.Less(t, own, cdn, "filters must work when the chart libraries can't load")
}

// jsCase is a JavaScript expression and the JSON of its value.
type jsCase struct{ name, expr, want string }

// checkJS evaluates the cases in Node, after the given source.
func checkJS(t *testing.T, source string, cases []jsCase) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	exprs := make([]string, len(cases))
	for i, c := range cases {
		exprs[i] = "() => " + c.expr
	}
	script := source + "\nconsole.log(JSON.stringify([" + strings.Join(exprs, ",\n") + "].map(f => f())));"
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	var got []json.RawMessage
	require.NoError(t, json.Unmarshal(out, &got), string(out))
	require.Len(t, got, len(cases))
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, string(got[i]))
		})
	}
}

// TestFilterLogic runs html_filters.js in Node, since Go has no JavaScript
// engine. The file holds only functions that don't touch the page.
func TestFilterLogic(t *testing.T) {
	const issue = `{severity: 'error', detector: 'magic_number', file: 'internal/a.go', text: 'magic number 42 internal/a.go'}`
	file := func(pattern, path string) string {
		return fmt.Sprintf(`matchesFile(%q, filePatternToRegExp(%q))`, path, pattern)
	}
	checkJS(t, htmlFiltersJS, []jsCase{
		{"empty pattern matches all", file("", "a.go"), `true`},
		{"plain text matches anywhere", file("REPORTER", "internal/reporter/html.go"), `true`},
		{"plain text misses", file("cmd", "internal/reporter/html.go"), `false`},
		{"plain text is not a regexp", file("a.go", "abgo"), `false`},
		{"glob without slash matches the file name", file("*_test.go", "internal/a_test.go"), `true`},
		{"glob without slash needs the whole name", file("*_test", "internal/a_test.go"), `false`},
		{"star stays in its directory", file("internal/*.go", "internal/reporter/html.go"), `false`},
		{"double star crosses directories", file("internal/**/*.go", "internal/reporter/sub/html.go"), `true`},
		{"double star matches no directory", file("internal/**/*.go", "internal/html.go"), `true`},
		{"trailing double star", file("internal/**", "internal/reporter/html.go"), `true`},
		{"glob matches below an absolute root", file("internal/*.go", "/src/app/internal/a.go"), `true`},
		{"glob starts at a directory name", file("internal/*.go", "myinternal/a.go"), `false`},
		{"question mark is one character", file("?.go", "ab.go"), `false`},
		{"glob escapes regexp characters", file("[id]*.ts", "pages/[id].ts"), `true`},
		{"issue without a file", file("*.go", ""), `false`},

		{"hash round trip", `parseFilterHash('#' + formatFilterHash({q: 'a&b c', severity: ['error', 'info'], detector: 'magic_number', file: 'a/**/*.go', language: 'go'}))`,
			`{"q":"a&b c","severity":["error","info"],"detector":"magic_number","file":"a/**/*.go","language":"go","project":"","author":""}`},
		{"no filters give an empty hash", `formatFilterHash(emptyFilters())`, `""`},
		{"hash keeps slashes readable", `formatFilterHash({q: '', severity: [], detector: '', file: 'a/*.go', language: ''})`, `"file=a/*.go"`},
		{"unknown severities are dropped", `parseFilterHash('#severity=fatal&severity=error&severity=error').severity`, `["error"]`},
		{"an anchor is not a filter", `hasFilterParams('#largest-files')`, `false`},
		{"a filter hash is a filter", `hasFilterParams('#q=x')`, `true`},

		{"no filters match", `matchesIssue(` + issue + `, emptyFilters())`, `true`},
		{"any chosen severity matches", `matchesIssue(` + issue + `, parseFilterHash('severity=info&severity=error'))`, `true`},
		{"other severity", `matchesIssue(` + issue + `, parseFilterHash('severity=info'))`, `false`},
		{"other detector", `matchesIssue(` + issue + `, parseFilterHash('detector=long_function'))`, `false`},
		{"other file", `matchesIssue(` + issue + `, parseFilterHash('file=cmd'))`, `false`},
		{"all search words in any order", `matchesIssue(` + issue + `, parseFilterHash('q=A.go MAGIC'))`, `true`},
		{"one search word missing", `matchesIssue(` + issue + `, parseFilterHash('q=magic zebra'))`, `false`},
		{"author in the hash", `parseFilterHash('#' + formatFilterHash(Object.assign(emptyFilters(), {author: 'Ana & Núñez'}))).author`, `"Ana & Núñez"`},
		{"other author", `matchesIssue(Object.assign(` + issue + `, {author: 'Ana'}), parseFilterHash('author=Luis'))`, `false`},
		{"same author", `matchesIssue(Object.assign(` + issue + `, {author: 'Ana'}), parseFilterHash('author=Ana'))`, `true`},
		{"filters combine", `matchesIssue(` + issue + `, parseFilterHash('severity=error&file=cmd'))`, `false`},

		{"other language", `matchesIssue(Object.assign(` + issue + `, {language: 'go'}), parseFilterHash('language=python'))`, `false`},
		{"same language", `matchesIssue(Object.assign(` + issue + `, {language: 'go'}), parseFilterHash('language=go'))`, `true`},
		{"the tab for all languages", `inView({language: 'go'}, emptyFilters())`, `true`},
		{"a view shows only in its own tab", `['', 'go', 'python'].map(tab => inView({view: 'go'}, {language: tab}))`, `[false,true,false]`},
		{"the view of all languages", `['', 'go'].map(tab => inView({view: ''}, {language: tab}))`, `[true,false]`},
		{"a language alone doesn't narrow", `isNarrowed(parseFilterHash('language=go'))`, `false`},
		{"a filter narrows", `isNarrowed(parseFilterHash('language=go&q=x'))`, `true`},

		{"project in the hash", `parseFilterHash('#' + formatFilterHash(Object.assign(emptyFilters(), {project: 'services/a b'}))).project`, `"services/a b"`},
		{"a project replaces the language", `parseFilterHash('language=go&project=api').language`, `""`},
		{"other project", `matchesIssue(Object.assign(` + issue + `, {projects: ['api', 'web']}), parseFilterHash('project=worker'))`, `false`},
		{"one of its projects", `matchesIssue(Object.assign(` + issue + `, {projects: ['api', 'web']}), parseFilterHash('project=web'))`, `true`},
		{"the view of a project", `['go', 'project:go'].map(view => inView({view}, parseFilterHash('project=go')))`, `[false,true]`},
		{"a project alone doesn't narrow", `isNarrowed(parseFilterHash('project=api'))`, `false`},

		{"numbers sort as numbers", `sortedOrder(['10', '9', '100'], 1)`, `[1,0,2]`},
		{"descending", `sortedOrder(['10', '9', '100'], -1)`, `[2,0,1]`},
		{"blanks go last ascending", `sortedOrder(['', '5', '1'], 1)`, `[2,1,0]`},
		{"blanks go last descending", `sortedOrder(['', '5', '9'], -1)`, `[2,1,0]`},
		{"text ignores case", `sortedOrder(['b', 'A', 'c'], 1)`, `[1,0,2]`},
		{"ties keep their order", `sortedOrder(['1', '1', '0'], -1)`, `[0,1,2]`},
	})
}

func TestHTMLReporter_CommentRatioIsAPercentage(t *testing.T) {
	result := dashboardResult()
	result.Metrics.CommentRatio = 0.187

	html := renderDashboard(t, result, nil, false)

	card := regexp.MustCompile(`<div class="stat-label">Comment Ratio</div>\s*<div class="stat-value">([^<]*)</div>`).FindStringSubmatch(html)
	require.NotNil(t, card)
	assert.Equal(t, "18.7%", card[1])
}
