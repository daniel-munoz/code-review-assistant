package analyzer

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const churnRoot = "/repo"

func churnFile(name string, lines int) *FileAnalysis {
	return languageFile(filepath.Join(churnRoot, name), lines, 0)
}

func churnConfig() *config.AnalysisConfig {
	cfg := config.Default().Analysis
	return &cfg
}

func TestAddChurn_NormalizesByFileSize(t *testing.T) {
	result := &AnalysisResult{Files: []*FileAnalysis{
		churnFile("big.go", 1000), churnFile("small.go", 50), churnFile("quiet.go", 10), churnFile("empty.go", 0),
	}}
	AddChurn(result, churnRoot, churnConfig(), &git.History{Commits: 7, Files: map[string]git.FileChanges{
		"big.go":     {Commits: 5, Added: 200, Removed: 100},
		"small.go":   {Commits: 2, Added: 60, Removed: 15},
		"empty.go":   {Commits: 1, Removed: 8},
		"deleted.go": {Commits: 4, Added: 999},
	}})

	assert.Equal(t, &FileChurn{Commits: 5, LinesAdded: 200, LinesRemoved: 100, Percent: 30}, result.Files[0].Churn)
	assert.Equal(t, &FileChurn{Commits: 2, LinesAdded: 60, LinesRemoved: 15, Percent: 150}, result.Files[1].Churn)
	assert.Equal(t, &FileChurn{}, result.Files[2].Churn, "measured, without changes")

	report := result.Churn
	assert.Equal(t, []int{90, 0, 7}, []int{report.Days, report.MaxCommits, report.Commits})
	assert.Equal(t, []int{3, 260, 123}, []int{report.FilesChanged, report.LinesAdded, report.LinesRemoved}, "only analyzed files")
	var top []string
	for _, f := range report.TopFiles {
		top = append(top, filepath.Base(f.Path))
	}
	assert.Equal(t, []string{"empty.go", "small.go", "big.go"}, top, "by percentage, without unchanged files")
	assert.Empty(t, result.Issues)
}

func TestAddChurn_Issues(t *testing.T) {
	for name, tc := range map[string]struct {
		changes   git.FileChanges
		threshold int
		want      bool
	}{
		"over the threshold":    {git.FileChanges{Commits: 3, Added: 200, Removed: 101}, 300, true},
		"at the threshold":      {git.FileChanges{Commits: 3, Added: 200, Removed: 100}, 300, false},
		"rewritten once":        {git.FileChanges{Commits: 2, Added: 900, Removed: 900}, 300, false},
		"lower threshold":       {git.FileChanges{Commits: 3, Added: 200}, 150, true},
		"threshold turned off":  {git.FileChanges{Commits: 30, Added: 9000}, 0, false},
		"a file without change": {git.FileChanges{}, 300, false},
	} {
		t.Run(name, func(t *testing.T) {
			result := &AnalysisResult{Files: []*FileAnalysis{churnFile("a.go", 100)}}
			cfg := churnConfig()
			cfg.ChurnThreshold = tc.threshold
			AddChurn(result, churnRoot, cfg, &git.History{Files: map[string]git.FileChanges{"a.go": tc.changes}})
			if !tc.want {
				assert.Empty(t, result.Issues)
				return
			}
			require.Len(t, result.Issues, 1)
			issue := result.Issues[0]
			assert.Equal(t, "high_churn", issue.Type)
			assert.Equal(t, "info", issue.Severity)
			assert.Equal(t, filepath.Join(churnRoot, "a.go"), issue.File)
			assert.Equal(t, tc.threshold, issue.Threshold)
			assert.Greater(t, issue.Value, tc.threshold)
		})
	}
}

func TestAddChurn_ExcludePatterns(t *testing.T) {
	cfg := churnConfig()
	cfg.ChurnExcludePatterns = []string{"**/migrations/**"}
	result := &AnalysisResult{Files: []*FileAnalysis{churnFile("app/migrations/m1.py", 10), churnFile("app/migrate.py", 10)}}
	changes := git.FileChanges{Commits: 9, Added: 90}
	AddChurn(result, churnRoot, cfg, &git.History{Files: map[string]git.FileChanges{
		filepath.Join("app", "migrations", "m1.py"): changes, filepath.Join("app", "migrate.py"): changes,
	}})

	assert.Nil(t, result.Files[0].Churn)
	assert.NotNil(t, result.Files[1].Churn)
	assert.Equal(t, 1, result.Churn.FilesChanged)
	assert.Len(t, result.Issues, 1)
}

func TestAddChurn_ListsTheTopFiles(t *testing.T) {
	result := &AnalysisResult{}
	history := &git.History{Files: map[string]git.FileChanges{}}
	for i := range 12 {
		name := string(rune('a'+i)) + ".go"
		result.Files = append(result.Files, churnFile(name, 100))
		history.Files[name] = git.FileChanges{Commits: 1, Added: i + 1}
	}
	AddChurn(result, churnRoot, churnConfig(), history)
	require.Len(t, result.Churn.TopFiles, 10)
	assert.Equal(t, filepath.Join(churnRoot, "l.go"), result.Churn.TopFiles[0].Path)
}

func TestChurn_JSON(t *testing.T) {
	result := &AnalysisResult{Files: []*FileAnalysis{churnFile("a.go", 3)}}
	AddChurn(result, churnRoot, churnConfig(), &git.History{Commits: 1, Files: map[string]git.FileChanges{"a.go": {Commits: 1, Added: 1}}})
	data, err := json.Marshal(result.Churn)
	require.NoError(t, err)
	assert.JSONEq(t, `{"days":90,"commits":1,"files_changed":1,"lines_added":1,"lines_removed":0,
		"top_files":[{"path":"/repo/a.go","commits":1,"lines_added":1,"lines_removed":0,"churn_percent":33.3}]}`, string(data))

	data, err = json.Marshal(&AnalysisResult{Files: []*FileAnalysis{churnFile("a.go", 3)}})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "churn", "absent when it was not measured")
}

func TestCombineProjects_Churn(t *testing.T) {
	history := &git.History{Commits: 4, Shallow: true, Files: map[string]git.FileChanges{
		"api/a.go":  {Commits: 3, Added: 30},
		"libs/l.go": {Commits: 4, Added: 80},
	}}
	part := func(name, own string, threshold int) ProjectResult {
		result := &AnalysisResult{Files: []*FileAnalysis{churnFile(own, 10), churnFile("libs/l.go", 20)}, Metrics: &AggregateMetrics{}}
		cfg := churnConfig()
		cfg.ChurnThreshold = threshold
		AddChurn(result, churnRoot, cfg, history)
		return ProjectResult{Name: name, Path: name, Languages: []LanguageResult{{Language: "go", DisplayName: "Go", Result: result}}}
	}
	combined := CombineProjects(churnRoot, []ProjectResult{part("api", "api/a.go", 200), part("web", "web/w.go", 500)})

	report := combined.Churn
	require.NotNil(t, report)
	assert.Equal(t, []int{4, 2, 110}, []int{report.Commits, report.FilesChanged, report.LinesAdded}, "the shared file counts once")
	assert.True(t, report.ShallowClone)
	require.Len(t, report.TopFiles, 2)
	assert.Equal(t, filepath.Join(churnRoot, "libs", "l.go"), report.TopFiles[0].Path)

	web := combined.ForProject("web").Churn
	require.NotNil(t, web)
	assert.Equal(t, []int{4, 1, 80}, []int{web.Commits, web.FilesChanged, web.LinesAdded})
	assert.Equal(t, 2, combined.ForLanguage("go").Churn.FilesChanged)

	var flagged [][]string
	for _, issue := range combined.Issues {
		flagged = append(flagged, issue.Projects)
	}
	assert.Equal(t, [][]string{{"api"}, {"api"}}, flagged, "each project has its own threshold")
}

func TestCombineLanguages_WithoutChurn(t *testing.T) {
	combined := CombineLanguages("/p", twoLanguages())
	assert.Nil(t, combined.Churn)
	assert.Nil(t, combined.ForLanguage("go").Churn)
}
