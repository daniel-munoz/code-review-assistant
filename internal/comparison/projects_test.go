package comparison

import (
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
	"github.com/stretchr/testify/assert"
)

func resultWithProjects(names ...string) *analyzer.AnalysisResult {
	r := resultWithLanguages("go")
	for _, name := range names {
		r.Projects = append(r.Projects, &analyzer.ProjectSummary{Name: name})
	}
	return r
}

func TestProjectMismatchNote(t *testing.T) {
	compare := func(previous, current *analyzer.AnalysisResult) *ComparisonResult {
		return NewComparator(5).Compare(current, previous, time.Now())
	}

	assert.Empty(t, compare(resultWithProjects("api", "web"), resultWithProjects("api", "web")).ProjectMismatchNote())
	assert.Empty(t, compare(resultWithLanguages("go"), resultWithLanguages("python")).ProjectMismatchNote())
	assert.Equal(t, "comparing runs over different projects (api, web → web); deltas include the added or removed files",
		compare(resultWithProjects("api", "web"), resultWithProjects("web")).ProjectMismatchNote())

	whole := compare(resultWithLanguages(), resultWithProjects("api"))
	assert.Contains(t, whole.ProjectMismatchNote(), "(one project → api)")
	assert.Empty(t, whole.LanguageMismatchNote(), "one note is enough")
}

func TestCompare_IssuesOfDifferentProjects(t *testing.T) {
	issue := func(project string) *analyzer.Issue {
		return &analyzer.Issue{Type: "low_comment_ratio", Language: "go", Projects: []string{project}}
	}
	previous := &analyzer.AnalysisResult{Issues: []*analyzer.Issue{issue("api")}}
	current := &analyzer.AnalysisResult{Issues: []*analyzer.Issue{issue("api"), issue("web")}}

	result := NewComparator(5).Compare(current, previous, time.Now())

	assert.Equal(t, []*analyzer.Issue{current.Issues[1]}, result.NewIssues)
}

func TestHistory_NotesDifferentProjects(t *testing.T) {
	notes := func(results ...*analyzer.AnalysisResult) []string {
		var runs []Run
		for _, r := range results {
			runs = append(runs, NewRun(&storage.StoredReport{Result: r}))
		}
		return NewComparator(5).NewHistory("/p", runs).Notes
	}

	assert.Equal(t, []string{"the runs cover different projects (one project; api, web); the trends include the added or removed files"},
		notes(resultWithLanguages(), resultWithProjects("api", "web")))
	assert.Empty(t, notes(resultWithProjects("api"), resultWithProjects("api")))
}
