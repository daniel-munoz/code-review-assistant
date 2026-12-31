package analyzer

import (
	"encoding/json"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func languageFile(path string, lines, comments int, complexities ...int) *FileAnalysis {
	m := &parser.FileMetrics{FilePath: path, TotalLines: lines, CodeLines: lines - 2*comments, CommentLines: comments}
	for _, c := range complexities {
		m.Functions = append(m.Functions, &parser.FunctionMetrics{Name: "f", Complexity: c, Lines: c * 10})
	}
	return &FileAnalysis{Path: path, Metrics: m}
}

func twoLanguages() []LanguageResult {
	return []LanguageResult{
		{Language: "go", DisplayName: "Go", Result: &AnalysisResult{
			TotalFiles: 1, TotalLines: 100, TotalCodeLines: 80, TotalFunctions: 3,
			Files:   []*FileAnalysis{languageFile("z.go", 100, 10, 1, 1, 1)},
			Issues:  []*Issue{{Type: "low_comment_ratio", Severity: "info"}},
			Metrics: &AggregateMetrics{AverageComplexity: 1},
			Coverage: &CoverageReport{AverageCoverage: 90, LowCoverageCount: 1, Packages: []*PackageCoverage{
				{PackagePath: "a", Coverage: 80}, {PackagePath: "b", Coverage: 100}, {PackagePath: "c", Skipped: true}}},
			Dependencies: &DependencyReport{TotalPackages: 1, HighImportCount: 1,
				Packages:             []*PackageDependencies{{PackageName: "src"}},
				CircularDependencies: []*CircularDependency{{Cycle: []string{"a", "b", "a"}}},
				Graph:                &dependencies.Graph{Nodes: []dependencies.GraphNode{{ID: "src", Name: "src"}}}},
		}},
		{Language: "python", DisplayName: "Python", Result: &AnalysisResult{
			TotalFiles: 1, TotalLines: 300, TotalCodeLines: 240, TotalFunctions: 1,
			Files:   []*FileAnalysis{languageFile("a.py", 300, 30, 9)},
			Issues:  []*Issue{{Type: "large_file", File: "a.py", Severity: "warning"}},
			Metrics: &AggregateMetrics{AverageComplexity: 9},
			Coverage: &CoverageReport{AverageCoverage: 30, Packages: []*PackageCoverage{{PackagePath: "src", Coverage: 30}},
				Incomplete: &coverage.Incomplete{Reason: "some tests failed", MissingModules: []coverage.MissingModule{}}},
			Dependencies: &DependencyReport{TotalPackages: 1, HighExternalCount: 2, DeclaredDependencies: []string{"flask"},
				Packages: []*PackageDependencies{{PackageName: "src"}},
				Graph: &dependencies.Graph{
					Nodes: []dependencies.GraphNode{{ID: "src", Name: "src"}, {ID: "external:flask", Name: "flask"}},
					Edges: []dependencies.GraphEdge{{From: "src", To: "external:flask"}}}},
		}},
	}
}

func TestCombineLanguages_Totals(t *testing.T) {
	r := CombineLanguages("/p", twoLanguages())

	assert.Equal(t, "/p", r.ProjectPath)
	assert.Equal(t, []int{2, 400, 320, 4}, []int{r.TotalFiles, r.TotalLines, r.TotalCodeLines, r.TotalFunctions})
	assert.InDelta(t, 3.0, r.Metrics.AverageComplexity, 0.001, "an average over functions, not over languages")
	assert.InDelta(t, 0.1, r.Metrics.CommentRatio, 0.001)
	assert.Equal(t, "a.py", r.Metrics.LargestFiles[0].Path)
	assert.Equal(t, "a.py", r.Files[0].Path, "files stay sorted by path")
}

func TestCombineLanguages_CoverageTotalsAreNotAveraged(t *testing.T) {
	parts := twoLanguages()
	js := parts[1].Result.Coverage
	js.Packages = append(js.Packages, &PackageCoverage{PackagePath: coverage.Total, Coverage: 10})

	r := CombineLanguages("/p", parts)
	assert.InDelta(t, 70, r.Coverage.AverageCoverage, 0.001, "of 80, 100 and 30")
	assert.Equal(t, 4, r.Coverage.PackageCount())
	assert.Len(t, r.Coverage.Packages, 5)
}

func TestCombineLanguages_TagsEverythingOnce(t *testing.T) {
	r := CombineLanguages("/p", twoLanguages())

	assert.Equal(t, []string{"python", "go"}, []string{r.Files[0].Language, r.Files[1].Language})
	assert.Equal(t, []string{"go", "python"}, []string{r.Issues[0].Language, r.Issues[1].Language})
	assert.Equal(t, "go", r.Coverage.Packages[0].Language)
	assert.Equal(t, "python", r.Coverage.Packages[3].Language)
	assert.Equal(t, "go", r.Dependencies.Packages[0].Language)
	assert.Equal(t, "python", r.Dependencies.Packages[1].Language)
	assert.Equal(t, "go", r.Dependencies.CircularDependencies[0].Language)
}

func TestCombineLanguages_Coverage(t *testing.T) {
	r := CombineLanguages("/p", twoLanguages())

	assert.InDelta(t, 70, r.Coverage.AverageCoverage, 0.001, "over the 3 measured packages")
	assert.Equal(t, 1, r.Coverage.LowCoverageCount)
	assert.Equal(t, "Python: some tests failed", r.Coverage.Incomplete.Summary())

	parts := twoLanguages()
	parts[0].Result.Coverage, parts[1].Result.Coverage = nil, nil
	assert.Nil(t, CombineLanguages("/p", parts).Coverage)
}

func TestCombineLanguages_MissingModules(t *testing.T) {
	parts := twoLanguages()
	parts[1].Result.Coverage.Incomplete = &coverage.Incomplete{Reason: "the run failed", ModulesReported: 1, ModulesExpected: 2,
		MissingModules: []coverage.MissingModule{{Name: ":app", Reason: "tests failed"}}}

	incomplete := CombineLanguages("/p", parts).Coverage.Incomplete

	assert.Equal(t, "1 of 2 modules reported", incomplete.Summary())
	assert.Equal(t, "Python: the run failed", incomplete.Reason)
	assert.Equal(t, ":app", incomplete.MissingModules[0].Name)
}

func TestCombineLanguages_Dependencies(t *testing.T) {
	deps := CombineLanguages("/p", twoLanguages()).Dependencies

	assert.Equal(t, []int{2, 1, 2}, []int{deps.TotalPackages, deps.HighImportCount, deps.HighExternalCount})
	assert.Equal(t, []string{"flask"}, deps.DeclaredDependencies)
	assert.Len(t, deps.Graph.Nodes, 3, "packages with the same name stay apart")
	assert.Equal(t, []dependencies.GraphEdge{{From: "python/src", To: "python/external:flask"}}, deps.Graph.Edges)
}

func TestCombineLanguages_LanguageBlocks(t *testing.T) {
	r := CombineLanguages("/p", twoLanguages())

	require.Len(t, r.Languages, 2)
	golang, python := r.Languages[0], r.Languages[1]
	assert.Equal(t, "go", golang.Language)
	assert.Equal(t, "Go", golang.DisplayName)
	assert.Equal(t, 1, golang.IssueCount)
	assert.InDelta(t, 1, golang.Metrics.AverageComplexity, 0.001)
	assert.InDelta(t, 90, golang.Coverage.AverageCoverage, 0.001)
	assert.Equal(t, 1, golang.Dependencies.CircularCount)
	assert.Equal(t, []string{"flask"}, python.Dependencies.DeclaredDependencies)
	assert.NotNil(t, python.Coverage.Incomplete)
}

func TestCombineLanguages_Scope(t *testing.T) {
	parts := twoLanguages()
	for i, file := range []string{"z.go", "a.py"} {
		parts[i].Result.Issues = []*Issue{{Type: "large_file", File: file}, {Type: "low_comment_ratio"}}
		parts[i].Result.Scope = &Scope{Mode: "staged", Files: []string{file},
			Lines: &LineScope{Context: 3, Issues: 1, TotalIssues: 2, Dropped: []*Issue{{Type: "long_function", File: file}}, Changed: map[string][]git.LineRange{file: {{Start: 1, End: 1}}}}}
	}

	scope := CombineLanguages("/p", parts).Scope

	assert.Equal(t, []string{"a.py", "z.go"}, scope.Files)
	assert.Equal(t, []int{3, 2, 4}, []int{scope.Lines.Context, scope.Lines.Issues, scope.Lines.TotalIssues})
	assert.Len(t, scope.Lines.Changed, 2)
}

func TestForLanguage(t *testing.T) {
	r := CombineLanguages("/p", twoLanguages())

	python := r.ForLanguage("python")

	require.NotNil(t, python)
	assert.Equal(t, 300, python.TotalLines)
	assert.Len(t, python.Files, 1)
	assert.Equal(t, "large_file", python.Issues[0].Type)
	assert.Len(t, python.Coverage.Packages, 1)
	assert.Len(t, python.Dependencies.Packages, 1)
	assert.Empty(t, python.Dependencies.CircularDependencies)
	assert.Len(t, python.Dependencies.Graph.Nodes, 2)
	assert.InDelta(t, 9, python.Metrics.AverageComplexity, 0.001)
	assert.Nil(t, r.ForLanguage("kotlin"))
}

func TestLanguageFieldsAreOnlyInCombinedJSON(t *testing.T) {
	single, err := json.Marshal(twoLanguages()[0].Result)
	require.NoError(t, err)
	assert.NotContains(t, string(single), `"language`)

	none, err := json.Marshal(CombineLanguages("/p", nil))
	require.NoError(t, err)
	assert.Contains(t, string(none), `"languages":[]`, "a combined run always lists its languages")
	assert.Contains(t, string(none), `"files":[]`)
	assert.Contains(t, string(none), `"issues":[]`)
}
