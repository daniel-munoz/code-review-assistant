package reporter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func authorsResult() *analyzer.AnalysisResult {
	result := dashboardResult()
	result.Files[0].Owners = []*analyzer.FileOwner{{Author: "Ana | <Núñez>", Lines: 900, Percent: 75}, {Author: "Luis", Lines: 300, Percent: 25}}
	periods := func(month, quarter, year int) map[int]analyzer.AuthorChanges {
		return map[int]analyzer.AuthorChanges{30: {Commits: month}, 90: {Commits: quarter}, 365: {Commits: year}}
	}
	result.Authors = &analyzer.AuthorReport{
		Active: map[int]int{30: 1, 90: 2, 365: 2},
		Authors: []*analyzer.AuthorStats{
			{
				Author: "Ana | <Núñez>", AuthorChanges: analyzer.AuthorChanges{Commits: 1210, LinesAdded: 24310, LinesRemoved: 9120, FilesTouched: 160},
				LinesOwned: 900, OwnershipPercent: 75, Functions: 1, AverageComplexity: 3.4, Periods: periods(12, 40, 180),
			},
			{Author: "Luis", AuthorChanges: analyzer.AuthorChanges{Commits: 5, LinesAdded: 6, LinesRemoved: 7, FilesTouched: 8}, LinesOwned: 300, OwnershipPercent: 25, Periods: periods(0, 1, 2)},
		},
		UncommittedLines: 1500, UnknownLines: 1,
	}
	return result
}

func TestConsoleReporter_Authors(t *testing.T) {
	out := render(t, "console", authorsResult(), nil)
	section := out[strings.Index(out, "AUTHORS (2)"):]
	assert.Regexp(t, `AUTHOR\s+COMMITS\s+30D\s+90D\s+365D\s+ADDED\s+REMOVED\s+FILES\s+OWNS\s+AVG COMPLEXITY`, section)
	assert.Regexp(t, `Ana \| <Núñez>\s+1,210\s+12\s+40\s+180\s+24,310\s+9,120\s+160\s+75\.0%\s+3\.4`, section)
	assert.Regexp(t, `Luis\s+5\s+0\s+1\s+2\s+6\s+7\s+8\s+25\.0%\s+-`, section, "nothing to average")
	assert.Contains(t, section, "Active authors: 1 in the last 30 days, 2 in 90, 2 in 365")
	assert.Contains(t, section, "Lines without an owner: 1,500 not committed yet, 1 older than this clone")

	assert.NotContains(t, out, "Owners:", "only with --verbose")
	assert.NotContains(t, render(t, "console", dashboardResult(), nil), "AUTHORS")
	verbose := captureStdout(t, func() {
		require.NoError(t, NewConsoleReporter(&config.OutputConfig{Format: "console", Verbose: true}).Report(authorsResult(), nil))
	})
	assert.Contains(t, verbose, "  Owners: Ana | <Núñez> 75.0%, Luis 25.0%\n")
}

func TestMarkdownReporter_Authors(t *testing.T) {
	out := render(t, "markdown", authorsResult(), nil)
	assert.Contains(t, out, "## Authors (2)")
	assert.Contains(t, out, "| Ana \\| &lt;Núñez&gt; | 1,210 | 12 | 40 | 180 | 24,310 | 9,120 | 160 | 75.0% | 3.4 |\n| Luis | 5 |")
	assert.Contains(t, out, "Active authors: 1 in the last 30 days")
	assert.NotContains(t, out, "Owners")
	assert.NotContains(t, render(t, "markdown", dashboardResult(), nil), "Author")
}

func TestHTMLReporter_Authors(t *testing.T) {
	result := authorsResult()
	result.Files[0].Language = "go"
	out := renderDashboard(t, result, nil, false)
	section := out[strings.Index(out, `id="contributors"`):]
	section = section[:strings.Index(section, "\n        </details>")]
	assert.Contains(t, section, "Ana | &lt;Núñez&gt;")
	assert.Contains(t, section, `<td data-sort="1210">1,210</td>`)
	assert.Contains(t, section, "Active authors: 1 in the last 30 days")
	assert.Contains(t, section, "internal/big.go")
	assert.Contains(t, section, "Ana | &lt;Núñez&gt; 75.0%, Luis 25.0%")
	assert.Contains(t, openingTag(t, section, `data-language="go"`), "data-item", "the language tabs filter the files")

	assert.NotContains(t, renderDashboard(t, dashboardResult(), nil, false), `id="contributors"`)
}

func TestSARIFReporter_Authors(t *testing.T) {
	var log struct {
		Runs []struct {
			Properties map[string]json.RawMessage
		}
	}
	result := authorsResult()
	result.Preset = "strict"
	require.NoError(t, json.Unmarshal([]byte(render(t, "sarif", result, nil)), &log))
	assert.JSONEq(t, `"strict"`, string(log.Runs[0].Properties["preset"]))
	assert.Contains(t, string(log.Runs[0].Properties["authors"]), "Núñez")

	assert.NotContains(t, render(t, "sarif", dashboardResult(), nil), "properties\": {\n        \"")
}

func TestReporters_ListTheFirstAuthors(t *testing.T) {
	result := authorsResult()
	result.Authors.Authors = nil
	result.Files[0].Owners = nil
	for i := range 12 {
		name := fmt.Sprintf("Author%02d", i)
		result.Authors.Authors = append(result.Authors.Authors, &analyzer.AuthorStats{Author: name})
		result.Files[0].Owners = append(result.Files[0].Owners, &analyzer.FileOwner{Author: name})
	}
	for _, format := range []string{"console", "markdown"} {
		out := render(t, format, result, nil)
		assert.Contains(t, out, "Author09", format)
		assert.NotContains(t, out, "Author10", format)
		assert.Contains(t, out, "2 more authors", format)
	}
	html := render(t, "html", result, nil)
	assert.Contains(t, html, "Author11")
	assert.Contains(t, html, "Author04 0.0% and 7 more")

	result.Authors.Authors = nil
	for _, format := range []string{"console", "markdown", "html"} {
		assert.NotContains(t, render(t, format, result, nil), "Active authors", format)
	}
}
