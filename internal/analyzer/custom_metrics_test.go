package analyzer

import (
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptr[T any](v T) *T { return &v }

// measuredResult has two files in p/a and one in p/b, of which the last was not
// covered or changed.
func measuredResult() *AnalysisResult {
	fn := func(complexity int, index float64) *parser.FunctionMetrics {
		return &parser.FunctionMetrics{Name: "f", Complexity: complexity, Parameters: 2, ReturnValues: 1, Lines: 10, HalsteadVolume: 50, Maintainability: &index}
	}
	covered := &PackageCoverage{PackagePath: "a", Coverage: 40}
	files := []*FileAnalysis{
		{
			Path: filepath.Join("p", "a", "one.go"), Coverage: covered, DuplicatedLines: 5, Maintainability: ptr(90.0),
			Metrics: &parser.FileMetrics{TotalLines: 100, CodeLines: 70, CommentLines: 20, BlankLines: 10, Imports: []string{"x", "y"}, Functions: []*parser.FunctionMetrics{fn(12, 80), fn(3, 100)}},
			Churn:   &FileChurn{Commits: 4, LinesAdded: 30, LinesRemoved: 10, Percent: 40}, Hotspot: &FileHotspot{Score: 75},
		},
		{
			Path: filepath.Join("p", "a", "two.go"), Coverage: covered, Maintainability: ptr(60.0),
			Metrics: &parser.FileMetrics{TotalLines: 50, CodeLines: 40, CommentLines: 5, BlankLines: 5, Functions: []*parser.FunctionMetrics{fn(5, 60)}},
			Churn:   &FileChurn{Commits: 1, LinesAdded: 5, Percent: 10}, Hotspot: &FileHotspot{Score: 10},
		},
		{Path: filepath.Join("p", "b", "empty.go"), Metrics: &parser.FileMetrics{TotalLines: 4, CodeLines: 2}},
	}
	return &AnalysisResult{
		ProjectPath: "p", Files: files, Issues: []*Issue{},
		Churn: &ChurnReport{}, Hotspots: &HotspotReport{}, Duplicates: &DuplicateReport{},
		Coverage: &CoverageReport{AverageCoverage: 40, Packages: []*PackageCoverage{covered, {PackagePath: "b", Skipped: true}, {PackagePath: "c", Error: "failed"}}},
	}
}

func addMetrics(t *testing.T, result *AnalysisResult, filter IssueFilter, configured ...config.CustomMetric) []*CustomMetric {
	t.Helper()
	metrics, err := NewMetrics(configured)
	require.NoError(t, err)
	AddCustomMetrics(result, metrics, MetricOptions{Root: "p", IssueFilter: filter})
	return result.CustomMetrics
}

// valuesOf returns the values by path, nil for those that can't be calculated.
func valuesOf(m *CustomMetric) map[string]any {
	values := map[string]any{}
	for _, v := range m.Values {
		values[filepath.ToSlash(v.Path)] = nil
		if v.Value != nil {
			values[filepath.ToSlash(v.Path)] = *v.Value
		}
	}
	return values
}

func TestCustomMetrics_NamesPerLevel(t *testing.T) {
	const one, two, empty = "p/a/one.go", "p/a/two.go", "p/b/empty.go"
	tests := []struct {
		formula string
		files   map[string]any
		a, all  any // Of the package p/a and of the project
	}{
		{"loc", map[string]any{one: 70.0, two: 40.0, empty: 2.0}, 110.0, 112.0},
		{"lines - comment_lines - blank_lines", map[string]any{one: 70.0, two: 40.0, empty: 4.0}, 110.0, 114.0},
		{"functions", map[string]any{one: 2.0, two: 1.0, empty: 0.0}, 3.0, 3.0},
		{"imports", map[string]any{one: 2.0, two: 0.0, empty: 0.0}, 2.0, 2.0},
		{"duplicated_lines", map[string]any{one: 5.0, two: 0.0, empty: 0.0}, 5.0, 5.0},
		{"changed_lines", map[string]any{one: 40.0, two: 5.0, empty: nil}, 45.0, 45.0},
		{"coverage", map[string]any{one: 40.0, two: 40.0, empty: nil}, 40.0, 40.0},
		{"count(coverage < 50)", map[string]any{one: 1.0, two: 1.0, empty: nil}, 1.0, 1.0},
		{"maintainability", map[string]any{one: 90.0, two: 60.0, empty: nil}, 75.0, 75.0},
		{"avg(maintainability)", map[string]any{one: 90.0, two: 60.0, empty: nil}, 80.0, 80.0},
		{"sum(complexity)", map[string]any{one: 15.0, two: 5.0, empty: 0.0}, 20.0, 20.0},
		{"max(parameters) + max(return_values) + max(function_lines) + max(halstead_volume)", map[string]any{one: 63.0, two: 63.0, empty: nil}, 63.0, 63.0},
		{"sum(complexity * loc)", map[string]any{one: 1050.0, two: 200.0, empty: 0.0}, 1250.0, 1250.0},
		{"max(commits)", map[string]any{one: 4.0, two: 1.0, empty: nil}, 4.0, 4.0},
		{"max(churn) + max(hotspot)", map[string]any{one: 115.0, two: 20.0, empty: nil}, 115.0, 115.0},
		{"0.1 + 0.2", map[string]any{one: 0.3, two: 0.3, empty: 0.3}, 0.3, 0.3},
		{"loc / 0", map[string]any{one: nil, two: nil, empty: nil}, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.formula, func(t *testing.T) {
			metric := func(level string) config.CustomMetric {
				return config.CustomMetric{Name: "m_" + level, Formula: tt.formula, Level: level}
			}
			got := addMetrics(t, measuredResult(), IssueFilter{}, metric("file"), metric("package"), metric("project"))
			require.Len(t, got, 3)
			assert.Equal(t, tt.files, valuesOf(got[0]))
			assert.Equal(t, tt.a, valuesOf(got[1])["p/a"])
			assert.Len(t, got[1].Values, 2)
			assert.Equal(t, map[string]any{"": tt.all}, valuesOf(got[2]))
		})
	}
}

func TestCustomMetrics_BareFileNames(t *testing.T) {
	got := addMetrics(t, measuredResult(), IssueFilter{}, config.CustomMetric{Name: "m", Formula: "commits + churn + hotspot"})
	assert.Equal(t, map[string]any{"p/a/one.go": 119.0, "p/a/two.go": 21.0, "p/b/empty.go": nil}, valuesOf(got[0]))
	assert.Empty(t, got[0].NotMeasured)
	assert.Equal(t, "file", got[0].Level)
}

func TestCustomMetrics_NotMeasured(t *testing.T) {
	result := measuredResult()
	result.Coverage, result.Churn, result.Hotspots, result.Duplicates = nil, nil, nil, nil
	for _, file := range result.Files {
		file.Coverage, file.Churn, file.Hotspot = nil, nil, nil
	}
	got := addMetrics(t, result, IssueFilter{}, config.CustomMetric{
		Name: "m", Formula: "loc + coverage + commits + churn + changed_lines + hotspot + duplicated_lines", Threshold: ptr(-1.0), Severity: "error",
	})
	assert.Equal(t, []string{"changed_lines", "churn", "commits", "coverage", "duplicated_lines", "hotspot"}, got[0].NotMeasured)
	assert.Equal(t, map[string]any{"p/a/one.go": nil, "p/a/two.go": nil, "p/b/empty.go": nil}, valuesOf(got[0]))
	assert.Empty(t, result.Issues, "no value is no issue")
}

func TestCustomMetrics_CoverageWithoutResults(t *testing.T) {
	result := measuredResult()
	result.Coverage = &CoverageReport{Packages: []*PackageCoverage{{Error: "failed"}}}
	got := addMetrics(t, result, IssueFilter{}, config.CustomMetric{Name: "m", Formula: "coverage", Level: "project"})
	assert.Equal(t, map[string]any{"": nil}, valuesOf(got[0]), "not 0")
}

func TestCustomMetrics_Issues(t *testing.T) {
	result := measuredResult()
	addMetrics(t, result, IssueFilter{},
		config.CustomMetric{Name: "big", Description: "Lines of code", Formula: "loc / 100", Threshold: ptr(0.4), Severity: "warning"},
		config.CustomMetric{Name: "low", Description: "Index", Formula: "maintainability", Level: "package", Threshold: ptr(75.5), FlagWhen: "below", Severity: "info"},
		config.CustomMetric{Name: "total", Description: "All code", Formula: "loc", Level: "project", Threshold: ptr(111.0), Severity: "error"},
		config.CustomMetric{Name: "equal", Description: "All code", Formula: "loc", Level: "project", Threshold: ptr(112.0), Severity: "error"},
		config.CustomMetric{Name: "quiet", Description: "No threshold", Formula: "loc"},
	)
	assert.Equal(t, []*Issue{
		{Severity: "warning", Type: "big", File: filepath.Join("p", "a", "one.go"), Message: "big is too high: Lines of code", ExactValue: ptr(0.7), ExactThreshold: ptr(0.4)},
		{Severity: "info", Type: "low", Message: "low of package a is too low", Value: 75, Threshold: 75, ExactValue: ptr(75.0), ExactThreshold: ptr(75.5)},
		{Severity: "error", Type: "total", Message: "total is too high", Value: 112, Threshold: 111, ExactValue: ptr(112.0), ExactThreshold: ptr(111.0)},
	}, result.Issues, "a value that equals the threshold is fine, and messages without a file have no numbers")
}

func TestCustomMetrics_RootPackage(t *testing.T) {
	result := &AnalysisResult{Files: []*FileAnalysis{{Path: filepath.Join("p", "main.go"), Metrics: &parser.FileMetrics{CodeLines: 9}}}}
	addMetrics(t, result, IssueFilter{}, config.CustomMetric{Name: "m", Formula: "loc", Level: "package", Threshold: ptr(1.0), Severity: "info"})
	require.Len(t, result.Issues, 1)
	assert.Equal(t, "m of package . is too high", result.Issues[0].Message)
}

func TestCustomMetrics_FilteredIssues(t *testing.T) {
	result := measuredResult()
	result.Scope = &Scope{Lines: &LineScope{Changed: map[string][]git.LineRange{}}}
	inFile := func(name string) func(*Issue) bool {
		return func(i *Issue) bool { return filepath.Base(i.File) == name }
	}
	addMetrics(t, result, IssueFilter{
		Touches: func(i *Issue) bool { return !inFile("two.go")(i) },
		Ignore: func(issues []*Issue) (kept, ignored []*Issue) {
			return filter(issues, func(i *Issue) bool { return !inFile("empty.go")(i) }), filter(issues, inFile("empty.go"))
		},
	}, config.CustomMetric{Name: "m", Formula: "loc", Threshold: ptr(1.0), Severity: "info"})

	require.Len(t, result.Issues, 1)
	assert.Equal(t, "one.go", filepath.Base(result.Issues[0].File))
	assert.Equal(t, 1, result.IgnoredIssues)
	assert.Len(t, result.Scope.Lines.Dropped, 1)
	assert.Equal(t, 1, result.Scope.Lines.Issues)
	assert.Equal(t, 2, result.Scope.Lines.TotalIssues)
}

func TestCustomMetrics_DisabledAndNone(t *testing.T) {
	assert.Nil(t, addMetrics(t, measuredResult(), IssueFilter{}, config.CustomMetric{Name: "m", Formula: "loc", Enabled: ptr(false)}))
	assert.Nil(t, addMetrics(t, measuredResult(), IssueFilter{}))
	_, err := NewMetrics([]config.CustomMetric{{Name: "m", Formula: "nope"}})
	assert.EqualError(t, err, `custom metric m: unknown name "nope"`)
}

func TestCustomMetrics_DiffRunHasOnlyFileMetrics(t *testing.T) {
	result := measuredResult()
	result.Scope = &Scope{}
	got := addMetrics(t, result, IssueFilter{},
		config.CustomMetric{Name: "a", Formula: "loc"},
		config.CustomMetric{Name: "b", Formula: "loc", Level: "package"},
		config.CustomMetric{Name: "c", Formula: "loc", Level: "project"})
	require.Len(t, got, 1, "a package or project needs all its files")
	assert.Equal(t, "a", got[0].Name)
}

func oneFile(path string, lines int) *AnalysisResult {
	metrics := &parser.FileMetrics{CodeLines: lines, TotalLines: lines}
	return &AnalysisResult{Files: []*FileAnalysis{{Path: path, Metrics: metrics}}, Metrics: &AggregateMetrics{}, Issues: []*Issue{}}
}

func perLevel(formula string) []config.CustomMetric {
	metric := func(level string) config.CustomMetric {
		return config.CustomMetric{Name: "m_" + level, Formula: formula, Level: level, Threshold: ptr(0.0), Severity: "info"}
	}
	return []config.CustomMetric{metric("file"), metric("package"), metric("project")}
}

func TestCustomMetrics_Languages(t *testing.T) {
	result := CombineLanguages("p", []LanguageResult{
		{Language: "go", DisplayName: "Go", Result: oneFile("p/a/x.go", 10)},
		{Language: "python", DisplayName: "Python", Result: oneFile("p/b/x.py", 5)},
		{Language: "java", DisplayName: "Java", Result: oneFile("p/a/x.java", 3)},
	})
	got := addMetrics(t, result, IssueFilter{}, perLevel("loc")...)

	assert.Equal(t, []*MetricValue{{Path: "p/a", Value: ptr(13.0)}, {Path: "p/b", Language: "python", Value: ptr(5.0)}}, got[1].Values)
	assert.Equal(t, []*MetricValue{{Value: ptr(18.0)}}, got[2].Values)
	for _, summary := range result.Languages {
		assert.Equal(t, len(result.ForLanguage(summary.Language).Issues), summary.IssueCount, summary.Language)
	}

	python := result.ForLanguage("python").CustomMetrics
	require.Len(t, python, 2, "without the metric of the whole project")
	assert.Equal(t, map[string]any{"p/b/x.py": 5.0}, valuesOf(python[0]))
	assert.Equal(t, map[string]any{"p/b": 5.0}, valuesOf(python[1]))
	assert.Len(t, got[0].Values, 3, "the whole result keeps its values")
}

func TestCustomMetrics_Projects(t *testing.T) {
	project := func(name, path string, lines int) ProjectResult {
		result := oneFile(path, lines)
		result.Files = append(result.Files, oneFile("p/shared/s.go", 1).Files...)
		covered := &PackageCoverage{Coverage: float64(lines)}
		result.Files[0].Coverage = covered
		result.Coverage = &CoverageReport{AverageCoverage: covered.Coverage, Packages: []*PackageCoverage{covered}}
		return ProjectResult{Name: name, Path: name, Languages: []LanguageResult{{Language: "go", DisplayName: "Go", Result: result}}}
	}
	result := CombineProjects("p", []ProjectResult{project("api", "p/api/x.go", 10), project("web", "p/web/x.go", 20)})
	got := addMetrics(t, result, IssueFilter{}, append(perLevel("loc"), config.CustomMetric{Name: "covered", Formula: "coverage", Level: "project"})...)

	assert.Equal(t, []*MetricValue{
		{Projects: []string{"api"}, Value: ptr(11.0)},
		{Projects: []string{"web"}, Value: ptr(21.0)},
	}, got[2].Values, "each project counts the shared file")
	assert.Equal(t, []*MetricValue{{Projects: []string{"api"}, Value: ptr(10.0)}, {Projects: []string{"web"}, Value: ptr(20.0)}}, got[3].Values)
	assert.Equal(t, &MetricValue{Path: "p/shared", Projects: []string{"api", "web"}, Language: "go", Value: ptr(1.0)}, got[1].Values[1])

	var messages []string
	for _, issue := range result.Issues {
		if issue.Type == "m_project" {
			messages = append(messages, issue.Message)
		}
	}
	assert.Equal(t, []string{"m_project of project api is too high", "m_project of project web is too high"}, messages)
	assert.Equal(t, len(result.ForProject("web").Issues), result.Projects[1].IssueCount)
	assert.Len(t, result.ForProject("web").CustomMetrics[2].Values, 1)
}

func TestMergeFiles_KeepsCoverage(t *testing.T) {
	covered := &PackageCoverage{Coverage: 5}
	a, b := oneFile("p/s.go", 1), oneFile("p/s.go", 1)
	b.Files[0].Coverage = covered
	files := mergeFiles([]part{{result: a}, {result: b}})
	require.Len(t, files, 1)
	assert.Same(t, covered, files[0].Coverage)
}
