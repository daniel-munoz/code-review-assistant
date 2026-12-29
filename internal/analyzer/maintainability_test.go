package analyzer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/maintainability"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// scoredFile has functions F0, F1 and so on with the given scores.
func scoredFile(path string, scores ...float64) *parser.FileMetrics {
	file := &parser.FileMetrics{FilePath: path, TotalLines: 10}
	for i, score := range scores {
		file.Functions = append(file.Functions, &parser.FunctionMetrics{
			Name: "F" + string(rune('0'+i)), StartLine: i + 1, EndLine: i + 1, Lines: 1, Complexity: 1, Maintainability: &score,
		})
	}
	return file
}

func analyzeScored(t *testing.T, minimum int, files ...*parser.FileMetrics) *AnalysisResult {
	t.Helper()
	cfg := config.Default().Analysis
	cfg.MinMaintainability, cfg.EnableCoverage = minimum, false
	result, err := NewAnalyzer(&cfg, status.NewSilentReporter(), nil, nil, nil).Analyze(".", files)
	require.NoError(t, err)
	return result
}

func lowIssues(result *AnalysisResult) []*Issue {
	return filter(result.Issues, func(i *Issue) bool { return i.Type == "low_maintainability" })
}

func TestMaintainability_Averages(t *testing.T) {
	result := analyzeScored(t, 65,
		scoredFile("app/a.go", 100, 50), // 75
		scoredFile("app/b.go", 90),
		scoredFile("app/none.go"),
		scoredFile("main.go", 60),
	)
	report := result.Maintainability
	require.NotNil(t, report)

	assert.InDelta(t, 75, *result.Files[0].Maintainability, 1e-9)
	assert.Nil(t, result.Files[2].Maintainability, "a file without functions has no score")

	assert.Equal(t, []*PackageMaintainability{
		{Path: ".", Score: 60, Category: maintainability.Low, Files: 1},
		{Path: "app", Score: 82.5, Category: maintainability.Medium, Files: 2},
	}, report.Packages, "a package is the average of its files, the lowest first")
	assert.InDelta(t, 75, report.Score, 1e-9, "the project is the average of all files, not of packages (71.3) or functions (75.0)")
	assert.Equal(t, maintainability.Medium, report.Category)
	assert.Equal(t, CategoryCounts{High: 2, Low: 2}, report.Functions)
}

func TestMaintainability_LowestFunctions(t *testing.T) {
	result := analyzeScored(t, 65, scoredFile("a.go", 85.1, 85, 40, 70), scoredFile("b.go", 1, 2, 3, 4, 5, 6, 7, 8))
	lowest := result.Maintainability.LowestFunctions
	require.Len(t, lowest, 10)
	assert.Equal(t, &FunctionMaintainability{
		File: "b.go", Function: "F0", Line: 1, Score: 1, Category: maintainability.Low, Complexity: 1, Lines: 1,
	}, lowest[0])
	assert.InDelta(t, 40, lowest[8].Score, 1e-9)
	assert.InDelta(t, 70, lowest[9].Score, 1e-9)

	lowest = analyzeScored(t, 65, scoredFile("a.go", 85.1, 85, 100)).Maintainability.LowestFunctions
	require.Len(t, lowest, 1, "functions in the high category are not listed")
	assert.Equal(t, "F1", lowest[0].Function)
	assert.NotNil(t, analyzeScored(t, 65, scoredFile("a.go", 100)).Maintainability.LowestFunctions, "[] in JSON, not null")
}

func TestMaintainability_Issue(t *testing.T) {
	issues := lowIssues(analyzeScored(t, 65, scoredFile("a.go", 64.9, 65, 100)))
	require.Len(t, issues, 1)
	assert.Equal(t, &Issue{
		Severity: "warning", Type: "low_maintainability", File: "a.go", Line: 1, EndLine: 1, Function: "F0",
		Message: "Function has a low maintainability index", Value: 64, Threshold: 65,
	}, issues[0])

	assert.Empty(t, lowIssues(analyzeScored(t, 0, scoredFile("a.go", 0))), "0 turns it off")
	assert.Len(t, lowIssues(analyzeScored(t, 100, scoredFile("a.go", 99.9, 100))), 1)
}

func TestMaintainability_NotMeasured(t *testing.T) {
	result := analyzeScored(t, 65, &parser.FileMetrics{FilePath: "a.go", Functions: []*parser.FunctionMetrics{{Name: "F", Lines: 1}}})
	assert.Nil(t, result.Maintainability)
	assert.Empty(t, lowIssues(result))
}

func TestMaintainability_CombinedLanguagesAndProjects(t *testing.T) {
	shared := scoredFile("lib/shared.go", 40)
	first := analyzeScored(t, 65, scoredFile("app/a.go", 100), shared)
	second := analyzeScored(t, 65, scoredFile("app/b.py", 80, 90), shared)

	combined := CombineLanguages(".", []LanguageResult{{Language: "go", Result: first}, {Language: "python", Result: second}})
	assert.InDelta(t, 75, combined.Maintainability.Score, 1e-9) // 100, 85 and 40: the shared file counts once
	assert.Equal(t, CategoryCounts{High: 2, Medium: 1, Low: 1}, combined.Maintainability.Functions)
	assert.Len(t, combined.Maintainability.Packages, 2)

	projects := CombineProjects(".", []ProjectResult{
		{Name: "one", Languages: []LanguageResult{{Language: "go", Result: analyzeScored(t, 65, scoredFile("app/a.go", 100), shared)}}},
		{Name: "two", Languages: []LanguageResult{{Language: "go", Result: analyzeScored(t, 0, scoredFile("web/b.go", 80), shared)}}},
	})
	assert.InDelta(t, 73.3, projects.Maintainability.Score, 1e-9)
	assert.InDelta(t, 70, projects.ForProject("one").Maintainability.Score, 1e-9)
	assert.InDelta(t, 60, projects.ForProject("two").Maintainability.Score, 1e-9)
	require.Len(t, lowIssues(projects), 1, "only the first project has a limit")
	assert.Equal(t, []string{"one"}, lowIssues(projects)[0].Projects)
}
