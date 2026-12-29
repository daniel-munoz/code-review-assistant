package reporter

import (
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func churnResult() *analyzer.AnalysisResult {
	result := dashboardResult()
	churn := analyzer.FileChurn{Commits: 9, LinesAdded: 3000, LinesRemoved: 1200, Percent: 350}
	result.Files[0].Churn = &churn
	result.Churn = &analyzer.ChurnReport{Days: 90, Commits: 25, FilesChanged: 1, LinesAdded: 3000, LinesRemoved: 1200,
		TopFiles: []*analyzer.ChurnedFile{{Path: "internal/big.go", FileChurn: churn}}}
	result.Issues = append(result.Issues, &analyzer.Issue{Type: "high_churn", Severity: "info", File: "internal/big.go",
		Message: "File has high churn for its size: 9 commits changed it", Value: 350, Threshold: 300})
	return result
}

func TestChurnPeriod(t *testing.T) {
	for want, report := range map[string]*analyzer.ChurnReport{
		"last 90 days":                     {Days: 90},
		"last day":                         {Days: 1},
		"last 50 commits":                  {MaxCommits: 50},
		"last 90 days, at most 50 commits": {Days: 90, MaxCommits: 50},
		"whole history":                    {},
		"last 90 days, cut off by a shallow clone": {Days: 90, ShallowClone: true},
	} {
		assert.Equal(t, want, churnPeriod(report))
	}
}

func TestConsoleReporter_Churn(t *testing.T) {
	out := render(t, "console", churnResult(), nil)
	section := out[strings.Index(out, "CODE CHURN (last 90 days)"):]
	assert.Regexp(t, `Commits\s+25`, section)
	assert.Regexp(t, `1\.\s+internal/big\.go\s+350\.0%\s+9 commits\s+\+3,000\s+-1,200`, section)
	assert.Contains(t, out, "  Churn: 350% (threshold: 300%)")

	assert.NotContains(t, render(t, "console", dashboardResult(), nil), "CHURN")
}

func TestMarkdownReporter_Churn(t *testing.T) {
	out := render(t, "markdown", churnResult(), nil)
	assert.Contains(t, out, "## Code Churn (last 90 days)")
	assert.Contains(t, out, "| 1 | `internal/big.go` | 350.0% | 9 | +3,000 | -1,200 |")
	assert.Contains(t, out, "**Churn:** 350% (threshold: 300%)")

	assert.NotContains(t, render(t, "markdown", dashboardResult(), nil), "Churn")
}

func TestReporters_ChurnWithoutChanges(t *testing.T) {
	result := dashboardResult()
	result.Churn = &analyzer.ChurnReport{Days: 90, TopFiles: []*analyzer.ChurnedFile{}}
	for _, format := range []string{"console", "markdown"} {
		assert.Contains(t, render(t, format, result, nil), "None of the analyzed files changed.", format)
	}
	assert.Contains(t, renderDashboard(t, result, nil, false), "None of the analyzed files changed.")
}

func TestReporters_FileDetailsHaveChurn(t *testing.T) {
	result := churnResult()
	var details strings.Builder
	details.WriteString(captureStdout(t, func() { NewConsoleReporter(nil).printFileDetails(result.Files) }))
	assert.Contains(t, details.String(), "Churn: 350.0% (9 commits, +3,000 -1,200 lines)")
}

func TestHTMLReporter_Churn(t *testing.T) {
	html := renderDashboard(t, churnResult(), nil, false)
	assert.Contains(t, html, `id="churn"`)
	assert.Contains(t, html, "last 90 days")
	assert.Contains(t, html, `<td data-sort="350">350.0%</td>`)
	assert.Contains(t, html, `<td data-sort="3000">+3,000</td>`)
	assert.Contains(t, html, "<strong>Churn:</strong> 350% (threshold: 300%)")
	card := statCardTag(t, html, "High Churn")
	assert.Contains(t, card, `href="#issues"`)
	assert.Contains(t, card, `data-detector="high_churn"`)
	assert.Contains(t, html, "High Churn (1)", "a choice in the detector filter")

	assert.NotContains(t, renderDashboard(t, dashboardResult(), nil, false), `id="churn"`)
}

func TestHTMLReporter_ChurnOfEachLanguage(t *testing.T) {
	golang := churnResult()
	python := &analyzer.AnalysisResult{Metrics: &analyzer.AggregateMetrics{}, Churn: &analyzer.ChurnReport{Days: 90, Commits: 25}}
	combined := analyzer.CombineLanguages("/p", []analyzer.LanguageResult{
		{Language: "go", DisplayName: "Go", Result: golang}, {Language: "python", DisplayName: "Python", Result: python},
	})
	html := renderDashboard(t, combined, nil, false)
	section := html[strings.Index(html, `id="churn"`):]
	section = section[:strings.Index(section, "</details>")]
	assert.Equal(t, 2, strings.Count(section, "internal/big.go"), "in the view of all and in the one of Go")
	assert.Equal(t, 1, strings.Count(section, "None of the analyzed files changed."))
}

func TestSARIFReporter_Churn(t *testing.T) {
	_, ok := sarifRuleCatalog["high_churn"]
	require.True(t, ok)
	assert.Equal(t, "File has high churn for its size: 9 commits changed it (350% > 300%)", sarifMessageText(churnResult().Issues[4]))
}
