package analyzer

import (
	"encoding/json"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// twoProjects share common.go. The limits of "worker" are stricter there.
func twoProjects() []ProjectResult {
	magic := func() *Issue { return &Issue{Type: "magic_number", File: "common.go", Line: 3, Message: "42"} }
	golang := func(own string, extra ...*Issue) LanguageResult {
		return LanguageResult{Language: "go", DisplayName: "Go", Result: &AnalysisResult{
			TotalFiles: 2, TotalLines: 150, TotalFunctions: 2,
			Files:   []*FileAnalysis{languageFile(own, 100, 0, 3), languageFile("common.go", 50, 0, 1)},
			Issues:  append([]*Issue{{Type: "low_comment_ratio"}, magic(), magic()}, extra...),
			Metrics: &AggregateMetrics{AverageComplexity: 2},
			Coverage: &CoverageReport{AverageCoverage: 60, Packages: []*PackageCoverage{{PackagePath: "x", Coverage: 60}},
				Incomplete: &coverage.Incomplete{Reason: "tests failed", MissingModules: []coverage.MissingModule{}}},
			Dependencies: &DependencyReport{TotalPackages: 1, Packages: []*PackageDependencies{{PackageName: "main"}},
				DeclaredDependencies: []string{"flask"},
				CircularDependencies: []*CircularDependency{{Cycle: []string{"a", "a"}}},
				Graph:                &dependencies.Graph{Nodes: []dependencies.GraphNode{{ID: "main"}}}},
		}}
	}
	worker := golang("worker/w.go", &Issue{Type: "large_file", File: "common.go", Threshold: 40})
	worker.Result.Files[1].LargeFile = true
	python := LanguageResult{Language: "python", DisplayName: "Python", Result: &AnalysisResult{
		TotalFiles: 1, TotalLines: 10, Files: []*FileAnalysis{languageFile("worker/a.py", 10, 0)},
		Issues: []*Issue{}, Metrics: &AggregateMetrics{},
	}}
	return []ProjectResult{
		{Name: "billing", Path: "services/billing", Languages: []LanguageResult{golang("billing/b.go")}},
		{Name: "worker", Path: "worker", Languages: []LanguageResult{worker, python}},
	}
}

func TestCombineProjects_CountsSharedFilesOnce(t *testing.T) {
	r := CombineProjects("/p", twoProjects())

	assert.Equal(t, []int{4, 260, 3}, []int{r.TotalFiles, r.TotalLines, r.TotalFunctions})
	require.Len(t, r.Files, 4)
	projects := map[string][]string{}
	for _, f := range r.Files {
		projects[f.Path] = f.Projects
	}
	assert.Equal(t, map[string][]string{
		"billing/b.go": {"billing"}, "worker/w.go": {"worker"}, "worker/a.py": {"worker"}, "common.go": {"billing", "worker"},
	}, projects)
	assert.InDelta(t, 7.0/3, r.Metrics.AverageComplexity, 0.001)
	assert.True(t, r.Files[1].LargeFile, "large by the limits of one project")
}

func TestCombineProjects_Issues(t *testing.T) {
	r := CombineProjects("/p", twoProjects())

	got := map[string][][]string{}
	for _, issue := range r.Issues {
		got[issue.Type] = append(got[issue.Type], issue.Projects)
	}
	assert.Equal(t, map[string][][]string{
		"low_comment_ratio": {{"billing"}, {"worker"}},
		"magic_number":      {{"billing", "worker"}, {"billing", "worker"}}, // both of them, each once
		"large_file":        {{"worker"}},
	}, got)
}

func TestCombineProjects_PackagesHaveOneProject(t *testing.T) {
	r := CombineProjects("/p", twoProjects())

	assert.Equal(t, []string{"billing", "worker"}, []string{r.Coverage.Packages[0].Project, r.Coverage.Packages[1].Project})
	assert.Equal(t, "worker", r.Dependencies.Packages[1].Project)
	assert.Equal(t, "worker", r.Dependencies.CircularDependencies[1].Project)
	assert.Equal(t, "billing/go/main", r.Dependencies.Graph.Nodes[0].ID)
	assert.Equal(t, []string{"flask"}, r.Dependencies.DeclaredDependencies)
	assert.Equal(t, "billing: tests failed; worker (Go): tests failed", r.Coverage.Incomplete.Reason)
}

func TestCombineProjects_Summaries(t *testing.T) {
	r := CombineProjects("/p", twoProjects())

	require.Len(t, r.Projects, 2)
	billing, worker := r.Projects[0], r.Projects[1]
	assert.Equal(t, "services/billing", billing.Path)
	assert.Equal(t, []string{"go"}, billing.Languages)
	assert.Equal(t, []int{2, 150, 3}, []int{billing.TotalFiles, billing.TotalLines, billing.IssueCount})
	assert.Equal(t, []string{"go", "python"}, worker.Languages)
	assert.Equal(t, []int{3, 160, 4}, []int{worker.TotalFiles, worker.TotalLines, worker.IssueCount})
	assert.InDelta(t, 60, worker.Coverage.AverageCoverage, 0.001)
	assert.Equal(t, 1, worker.Dependencies.CircularCount)

	require.Len(t, r.Languages, 2)
	golang := r.Languages[0]
	assert.Equal(t, "go", golang.Language)
	assert.Equal(t, []int{3, 250, 5}, []int{golang.TotalFiles, golang.TotalLines, golang.IssueCount}, "over both projects, shared files once")
	assert.Equal(t, 2, golang.Dependencies.TotalPackages)
}

func TestCombineProjects_ChangedLines(t *testing.T) {
	parts := twoProjects()
	for i, own := range []string{"billing/b.go", "worker/w.go"} {
		result := parts[i].Languages[0].Result
		result.Scope = &Scope{Mode: "staged", Files: []string{"common.go", own}, Lines: &LineScope{
			Issues: 2, TotalIssues: 3, Changed: map[string][]git.LineRange{"common.go": {{Start: 1, End: 1}}, own: {}},
			Dropped: []*Issue{{Type: "long_function", File: "common.go", Line: 9}},
		}}
	}
	parts[1].Languages = parts[1].Languages[:1]

	r := CombineProjects("/p", parts)

	assert.Equal(t, []string{"billing/b.go", "common.go", "worker/w.go"}, r.Scope.Files)
	assert.Len(t, r.Scope.Lines.Changed, 3)
	assert.Equal(t, []int{3, 4}, []int{r.Scope.Lines.Issues, r.Scope.Lines.TotalIssues}, "a shared issue counts once")
}

func TestForProject(t *testing.T) {
	r := CombineProjects("/p", twoProjects())

	worker := r.ForProject("worker")

	require.NotNil(t, worker)
	assert.Equal(t, 160, worker.TotalLines)
	assert.Len(t, worker.Files, 3)
	assert.Len(t, worker.Issues, 4)
	assert.Len(t, worker.Coverage.Packages, 1)
	assert.Len(t, worker.Dependencies.Packages, 1)
	assert.Len(t, worker.Dependencies.CircularDependencies, 1)
	assert.Nil(t, r.ForProject("other"))
	assert.Len(t, r.ForLanguage("go").Files, 3)
}

func TestProjectFieldsAreOnlyInProjectJSON(t *testing.T) {
	languages, err := json.Marshal(CombineLanguages("/p", twoLanguages()))
	require.NoError(t, err)
	assert.NotContains(t, string(languages), `"project`+`s`)
	assert.NotContains(t, string(languages), `"project"`)

	none, err := json.Marshal(CombineProjects("/p", nil))
	require.NoError(t, err)
	assert.Contains(t, string(none), `"projects":[]`)
	assert.Contains(t, string(none), `"languages":[]`)
}
