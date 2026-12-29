package analyzer

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hotspotFile returns a file that some commits changed, with one function for
// each complexity.
func hotspotFile(name string, commits int, complexities ...int) *FileAnalysis {
	file := languageFile(filepath.Join(churnRoot, name), 100, 0, complexities...)
	file.Churn = &FileChurn{Commits: commits}
	return file
}

func measured(files ...*FileAnalysis) *AnalysisResult {
	return &AnalysisResult{Files: files, Churn: &ChurnReport{}, Metrics: &AggregateMetrics{}}
}

func addHotspots(result *AnalysisResult, cfg *config.AnalysisConfig) {
	AddHotspots([]HotspotPart{{Result: result, Config: cfg}}, cfg)
}

func TestAddHotspots_ScoresAndRanks(t *testing.T) {
	unmeasured := languageFile("/repo/generated.go", 100, 0, 90)
	result := measured(
		hotspotFile("hot.go", 8, 20, 20), // both high
		hotspotFile("busy.go", 10, 4),    // changes often, simple
		hotspotFile("stable.go", 0, 50),  // complex, never changes
		hotspotFile("quiet.go", 2, 4),    // both low
		hotspotFile("constants.go", 8),   // no functions
		unmeasured,                       // left out of churn
	)
	addHotspots(result, churnConfig())

	want := []*FileHotspot{
		{Score: 80, ChurnRank: 2, ComplexityRank: 2, Complexity: 40},  // sqrt(8/10 * 40/50)
		{Score: 28.3, ChurnRank: 1, ComplexityRank: 3, Complexity: 4}, // sqrt(10/10 * 4/50)
		{Score: 0, ChurnRank: 5, ComplexityRank: 1, Complexity: 50},
		{Score: 12.6, ChurnRank: 4, ComplexityRank: 3, Complexity: 4}, // sqrt(2/10 * 4/50)
		{Score: 0, ChurnRank: 2, ComplexityRank: 5, Complexity: 0},    // the same rank as hot.go
	}
	for i, hotspot := range want {
		got := result.Files[i].Hotspot
		require.NotNil(t, got, result.Files[i].Path)
		got.recommendation = ""
		assert.Equal(t, hotspot, got, result.Files[i].Path)
	}
	assert.Nil(t, unmeasured.Hotspot)

	report := result.Hotspots
	assert.Equal(t, 5, report.FilesRanked)
	var top []string
	for _, f := range report.TopFiles {
		top = append(top, filepath.Base(f.Path))
	}
	assert.Equal(t, []string{"hot.go", "busy.go", "quiet.go"}, top, "without the files that score 0")
	assert.Equal(t, 8, report.TopFiles[0].Commits)
}

func TestAddHotspots_Weights(t *testing.T) {
	scores := func(churn, complexity float64) []float64 {
		cfg := churnConfig()
		cfg.HotspotChurnWeight, cfg.HotspotComplexityWeight = churn, complexity
		result := measured(hotspotFile("busy.go", 10, 10), hotspotFile("complex.go", 1, 100))
		addHotspots(result, cfg)
		assert.Equal(t, []float64{churn, complexity}, []float64{result.Hotspots.ChurnWeight, result.Hotspots.ComplexityWeight})
		return []float64{result.Files[0].Hotspot.Score, result.Files[1].Hotspot.Score}
	}
	assert.Equal(t, []float64{31.6, 31.6}, scores(1, 1), "the same weight")
	assert.Equal(t, scores(1, 1), scores(3, 3), "only the ratio counts")
	assert.Equal(t, []float64{56.2, 17.8}, scores(3, 1), "0.1^(1/4) and 0.1^(3/4)")
	assert.Equal(t, []float64{17.8, 56.2}, scores(1, 3))
}

func TestAddHotspots_Issues(t *testing.T) {
	for name, tc := range map[string]struct {
		commits, complexity int
		threshold           int
		want                bool
	}{
		"over the threshold":                {5, 40, 49, true}, // score 50
		"over it by a fraction":             {5, 41, 50, true}, // score 50.6
		"at the threshold":                  {5, 40, 50, false},
		"changed too few times":             {2, 80, 50, false},
		"no function over the limit":        {10, 10, 30, false}, // score 35.4
		"a function just over the limit":    {10, 11, 30, true},
		"threshold turned off":              {9, 70, 0, false},
		"complex, but nobody has to change": {0, 80, 50, false},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := churnConfig()
			cfg.HotspotThreshold = tc.threshold
			top := hotspotFile("top.go", 10, 80)
			result := measured(hotspotFile("a.go", tc.commits, tc.complexity))
			AddHotspots([]HotspotPart{{result, cfg}, {measured(top), &config.AnalysisConfig{}}}, cfg)
			if !tc.want {
				assert.Empty(t, result.Issues)
				return
			}
			require.Len(t, result.Issues, 1)
			issue := result.Issues[0]
			assert.Equal(t, []string{"hotspot", "info", filepath.Join(churnRoot, "a.go")}, []string{issue.Type, issue.Severity, issue.File})
			assert.Equal(t, tc.threshold, issue.Threshold)
			assert.Greater(t, issue.Value, tc.threshold)
		})
	}
}

func TestAddHotspots_Recommendations(t *testing.T) {
	recommend := func(file *FileAnalysis) string {
		result := measured(file)
		addHotspots(result, churnConfig())
		return result.Hotspots.TopFiles[0].Recommendation
	}
	complexFile := hotspotFile("a.go", 1, 3, 25)
	complexFile.Metrics.Functions[1] = &parser.FunctionMetrics{Name: "Run", ReceiverType: "*App", Complexity: 25}
	assert.Equal(t, "Split up *App.Run (complexity 25, limit 10).", recommend(complexFile))

	assert.Equal(t, "Split up f (complexity 25, limit 10) and 1 other function over the limit.", recommend(hotspotFile("a.go", 1, 12, 25)))
	assert.Equal(t, "Split up f (complexity 25, limit 10) and 2 other functions over the limit.", recommend(hotspotFile("a.go", 1, 12, 25, 11)))

	large := hotspotFile("a.go", 1, 5, 25)
	large.LargeFile = true
	assert.Equal(t, "Split up f (complexity 25, limit 10). Move part of the file elsewhere: it has 100 lines.", recommend(large))

	large = hotspotFile("a.go", 1, 5)
	large.LargeFile = true
	assert.Equal(t, "Move part of the file elsewhere: it has 100 lines.", recommend(large))

	assert.Equal(t, "Every function is within the limit of 10. Separate the ones that change often from the rest.", recommend(hotspotFile("a.go", 1, 5)))
}

func TestAddHotspots_ListsAsManyAsAsked(t *testing.T) {
	list := func(count int) int {
		cfg := churnConfig()
		if count > 0 {
			cfg.HotspotCount = count
		}
		result := measured()
		for i := range 15 {
			result.Files = append(result.Files, hotspotFile(string(rune('a'+i))+".go", i+1, 5))
		}
		addHotspots(result, cfg)
		assert.Equal(t, filepath.Join(churnRoot, "o.go"), result.Hotspots.TopFiles[0].Path)
		return len(result.Hotspots.TopFiles)
	}
	assert.Equal(t, 10, list(0), "the default")
	assert.Equal(t, 3, list(3))
	assert.Equal(t, 15, list(20))
}

func TestAddHotspots_WithoutChurn(t *testing.T) {
	result := &AnalysisResult{Files: []*FileAnalysis{languageFile("a.go", 10, 0, 5)}}
	addHotspots(result, churnConfig())
	assert.Nil(t, result.Hotspots)
	assert.Nil(t, result.Files[0].Hotspot)
	data, err := json.Marshal(result)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "hotspot")
}

func TestAddHotspots_NothingChanged(t *testing.T) {
	result := measured(hotspotFile("a.go", 0, 5), hotspotFile("b.go", 0))
	addHotspots(result, churnConfig())
	assert.Zero(t, result.Files[0].Hotspot.Score)
	assert.NotNil(t, result.Hotspots.TopFiles, "[] in JSON")
	assert.Empty(t, result.Hotspots.TopFiles)
}

func TestHotspots_JSON(t *testing.T) {
	result := measured(hotspotFile("a.go", 4, 12))
	addHotspots(result, churnConfig())
	data, err := json.Marshal(result.Hotspots)
	require.NoError(t, err)
	assert.JSONEq(t, `{"churn_weight":1,"complexity_weight":1,"files_ranked":1,"top_files":[{"path":"/repo/a.go","score":100,
		"churn_rank":1,"complexity_rank":1,"commits":4,"complexity":12,"recommendation":"Split up f (complexity 12, limit 10)."}]}`, string(data))
	data, err = json.Marshal(result.Files[0].Hotspot)
	require.NoError(t, err)
	assert.JSONEq(t, `{"score":100,"churn_rank":1,"complexity_rank":1,"complexity":12}`, string(data))
}

// The files of all projects are ranked together, and a shared one counts once.
func TestCombineProjects_Hotspots(t *testing.T) {
	cfg := churnConfig()
	strict := *cfg
	strict.HotspotThreshold = 20
	api := measured(hotspotFile("api/a.go", 10, 40), hotspotFile("libs/l.go", 5, 20))
	web := measured(hotspotFile("web/w.go", 4, 30), hotspotFile("libs/l.go", 5, 20))
	AddHotspots([]HotspotPart{{api, cfg}, {web, &strict}}, cfg)
	combined := CombineProjects(churnRoot, []ProjectResult{
		{Name: "api", Path: "api", Languages: []LanguageResult{{Language: "go", DisplayName: "Go", Result: api}}},
		{Name: "web", Path: "web", Languages: []LanguageResult{{Language: "go", DisplayName: "Go", Result: web}}},
	})

	report := combined.Hotspots
	require.NotNil(t, report)
	assert.Equal(t, 3, report.FilesRanked)
	require.Len(t, report.TopFiles, 3)
	shared := report.TopFiles[2]
	assert.Equal(t, filepath.Join(churnRoot, "libs", "l.go"), shared.Path)
	assert.Equal(t, []int{2, 3}, []int{shared.ChurnRank, shared.ComplexityRank})
	assert.Equal(t, 50.0, shared.Score)

	view := combined.ForProject("web").Hotspots
	require.Len(t, view.TopFiles, 2)
	assert.Equal(t, 3, view.FilesRanked, "ranks are still over the whole run")
	assert.Equal(t, 3, view.TopFiles[0].ChurnRank)

	var flagged [][]string
	for _, issue := range combined.Issues {
		flagged = append(flagged, issue.Projects)
	}
	assert.Equal(t, [][]string{{"api"}, {"web"}, {"web"}}, flagged, "each project has its own threshold")
}
