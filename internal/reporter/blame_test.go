package reporter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func blameResult() *analyzer.AnalysisResult {
	result := dashboardResult()
	ana := &analyzer.LineChange{Commit: strings.Repeat("a1b2c3d4", 5), Author: "Ana | <Núñez>", Date: time.Date(2026, 3, 1, 23, 30, 0, 0, time.FixedZone("", -8*3600))}
	luis := &analyzer.LineChange{Commit: strings.Repeat("9f8e7d6c", 5), Author: "Luis", Date: time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)}
	result.Issues[0].Blame = &analyzer.IssueBlame{Introduced: ana, LastChanged: luis}
	result.Issues[1].Blame = &analyzer.IssueBlame{Introduced: luis, LastChanged: luis}
	result.Issues[2].Blame = &analyzer.IssueBlame{LastChanged: &analyzer.LineChange{Uncommitted: true}}
	result.Blame = &analyzer.BlameReport{
		Authors:     []*analyzer.AuthorIssues{{Author: "Ana | <Núñez>", Issues: 1, Errors: 1}, {Author: "Luis", Issues: 1, Info: 1}},
		Uncommitted: 3,
		Unknown:     1,
	}
	return result
}

func TestConsoleReporter_Blame(t *testing.T) {
	out := render(t, "console", blameResult(), nil)
	assert.Contains(t, out, "  Introduced: a1b2c3d by Ana | <Núñez> on 2026-03-01\n  Last changed: 9f8e7d6 by Luis on 2026-05-02\n")
	assert.Contains(t, out, "  Introduced and last changed: 9f8e7d6 by Luis on 2026-05-02\n")
	assert.Contains(t, out, "  Last changed: not committed yet\n")
	section := out[strings.Index(out, "ISSUES BY AUTHOR"):]
	assert.Regexp(t, `Ana \| <Núñez>\s+1\s+1\s+0\s+0`, section)
	assert.Regexp(t, `Not committed yet\s+3`, section)
	assert.Regexp(t, `Unknown\s+1`, section)

	assert.NotContains(t, render(t, "console", dashboardResult(), nil), "AUTHOR")
}

func TestMarkdownReporter_Blame(t *testing.T) {
	out := render(t, "markdown", blameResult(), nil)
	assert.Contains(t, out, "  - **Introduced:** a1b2c3d by Ana \\| &lt;Núñez&gt; on 2026-03-01\n  - **Last changed:** 9f8e7d6 by Luis on 2026-05-02\n")
	assert.Contains(t, out, "## Issues by Author")
	assert.Contains(t, out, "| Ana \\| &lt;Núñez&gt; | 1 | 1 | 0 | 0 |\n| Luis | 1 | 0 | 0 | 1 |\n| Not committed yet | 3 | - | - | - |\n| Unknown | 1 | - | - | - |\n")

	assert.NotContains(t, render(t, "markdown", dashboardResult(), nil), "Author")
}

func TestReporters_BlameListsTheFirstAuthors(t *testing.T) {
	result := blameResult()
	result.Blame = &analyzer.BlameReport{}
	for i := range 12 {
		result.Blame.Authors = append(result.Blame.Authors, &analyzer.AuthorIssues{Author: fmt.Sprintf("Author%02d", i), Issues: 1})
	}
	for _, format := range []string{"console", "markdown"} {
		out := render(t, format, result, nil)
		assert.Contains(t, out, "Author09", format)
		assert.NotContains(t, out, "Author10", format)
		assert.Contains(t, out, "2 more authors", format)
	}
	assert.Contains(t, render(t, "html", result, nil), "Author11")

	result.Blame = &analyzer.BlameReport{}
	for _, format := range []string{"console", "markdown", "html"} {
		assert.NotContains(t, strings.ToLower(render(t, format, result, nil)), "issues by author", format)
	}
}

func TestSARIFReporter_Blame(t *testing.T) {
	var log struct {
		Runs []struct {
			Results []struct {
				Message    struct{ Text string }
				Properties map[string]any
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, "sarif", blameResult(), nil)), &log))
	results := log.Runs[0].Results
	blame := results[0].Properties["blame"].(map[string]any)
	assert.Equal(t, "Ana | <Núñez>", blame["introduced"].(map[string]any)["author"])
	assert.NotContains(t, results[0].Message.Text, "Ana", "code scanning tells alerts apart by their text")

	assert.NotContains(t, render(t, "sarif", dashboardResult(), nil), `"blame"`)
}

func TestHTMLReporter_Blame(t *testing.T) {
	html := renderDashboard(t, blameResult(), nil, false)
	assert.Contains(t, html, `data-author="Ana | &lt;Núñez&gt;"`)
	assert.Contains(t, html, `data-author="Unknown"`)
	assert.Contains(t, html, `<strong>Introduced:</strong> <code title="`+strings.Repeat("a1b2c3d4", 5)+`">a1b2c3d</code> by Ana | &lt;Núñez&gt; on 2026-03-01`)
	assert.Contains(t, html, `<strong>Last changed:</strong> not committed yet`)
	assert.Contains(t, html, `<option value="Luis">Luis (1)</option>`)
	assert.Contains(t, html, `<option value="Not committed yet">Not committed yet (3)</option>`)
	assert.Contains(t, html, `href="#author=Ana&#43;%7C&#43;%3CN%C3%BA%C3%B1ez%3E"`)

	html = renderDashboard(t, dashboardResult(), nil, false)
	assert.NotContains(t, html, "data-author=")
	assert.NotContains(t, html, `<select id="filter-author"`)
	assert.NotContains(t, html, `id="authors"`)
}

func TestHTMLReporter_BlamePerLanguage(t *testing.T) {
	result := blameResult()
	for i, issue := range result.Issues {
		issue.Language = []string{"go", "python"}[min(i, 1)]
	}
	result.Languages = []*analyzer.LanguageSummary{
		{Language: "go", DisplayName: "Go", Summary: analyzer.Summary{Metrics: &analyzer.AggregateMetrics{}}},
		{Language: "python", DisplayName: "Python", Summary: analyzer.Summary{Metrics: &analyzer.AggregateMetrics{}}},
	}
	html := renderDashboard(t, result, nil, false)
	assert.Contains(t, html, `href="#author=Luis&amp;language=python"`)
	assert.NotContains(t, html, `href="#author=Luis&amp;language=go"`)
}
