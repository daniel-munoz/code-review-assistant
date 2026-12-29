package comparison

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resultWithLanguages(names ...string) *analyzer.AnalysisResult {
	r := &analyzer.AnalysisResult{}
	for _, name := range names {
		r.Languages = append(r.Languages, &analyzer.LanguageSummary{Language: name})
	}
	return r
}

func TestLanguageMismatchNote(t *testing.T) {
	note := func(previous, current *analyzer.AnalysisResult) string {
		return NewComparator(5).Compare(current, previous, time.Now()).LanguageMismatchNote()
	}

	assert.Empty(t, note(resultWithLanguages(), resultWithLanguages()))
	assert.Empty(t, note(resultWithLanguages("go", "python"), resultWithLanguages("go", "python")))
	assert.Equal(t, "comparing runs over different languages (one language → go, python); deltas include the added or removed files",
		note(resultWithLanguages(), resultWithLanguages("go", "python")))
	assert.Contains(t, note(resultWithLanguages("go", "python"), resultWithLanguages("go")), "(go, python → go)")
}

func TestCompare_IssuesOfDifferentLanguages(t *testing.T) {
	inFile := func(language string) *analyzer.Issue {
		return &analyzer.Issue{Type: "large_file", File: "a.go", Language: language}
	}
	project := func(language string) *analyzer.Issue {
		return &analyzer.Issue{Type: "low_comment_ratio", Language: language}
	}
	previous := &analyzer.AnalysisResult{Issues: []*analyzer.Issue{inFile(""), project("go")}}
	current := &analyzer.AnalysisResult{Issues: []*analyzer.Issue{inFile("go"), project("go"), project("python")}}

	result := NewComparator(5).Compare(current, previous, time.Now())

	assert.Equal(t, []*analyzer.Issue{current.Issues[2]}, result.NewIssues, "the file is the same issue with or without a language")
	assert.Empty(t, result.FixedIssues)
}

func TestHistory_NotesDifferentLanguages(t *testing.T) {
	history := func(results ...*analyzer.AnalysisResult) *History {
		var runs []Run
		for _, r := range results {
			runs = append(runs, NewRun(&storage.StoredReport{Result: r}))
		}
		return NewComparator(5).NewHistory("/p", runs)
	}

	mixed := history(resultWithLanguages(), resultWithLanguages("go", "python"))
	assert.Equal(t, []string{"the runs cover different languages (one language; go, python); the trends include the added or removed files"}, mixed.Notes)
	assert.Empty(t, history(resultWithLanguages("go"), resultWithLanguages("go")).Notes)

	data, err := json.Marshal(mixed.Runs)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"languages":["go","python"]`)
	assert.NotContains(t, string(data), `"languages":null`)
}

func TestCompare_CustomMetricIssuesOfPackages(t *testing.T) {
	exact := 1.5
	issue := func(pkg string) *analyzer.Issue {
		return &analyzer.Issue{Type: "risk", Message: "risk of package " + pkg + " is too high", ExactValue: &exact}
	}
	added, fixed := NewComparator(5).categorizeIssues([]*analyzer.Issue{issue("a"), issue("b")}, []*analyzer.Issue{issue("a"), issue("c")})
	assert.Equal(t, []*analyzer.Issue{issue("b")}, added)
	assert.Equal(t, []*analyzer.Issue{issue("c")}, fixed)
}
