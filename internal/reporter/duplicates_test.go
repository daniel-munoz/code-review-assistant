package reporter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// duplicatedResult has the given number of groups, the first with 7 places.
func duplicatedResult(t *testing.T, groups int) *analyzer.AnalysisResult {
	t.Helper()
	result := scoredResult(t, scoredFile("web/app.go", 100))
	result.Duplicates = &analyzer.DuplicateReport{MinLines: 5, MinTokens: 50, DuplicatedLines: 1512, CodeLines: 24060, Percent: 6.3, Groups: []*analyzer.DuplicateGroup{}}
	for i := range groups {
		group := &analyzer.DuplicateGroup{Kind: analyzer.SimilarDuplicate, Lines: 100 - i, Tokens: 300}
		count := 2
		if i == 0 {
			group.Kind, count = analyzer.ExactDuplicate, 7
		}
		for j := range count {
			group.Places = append(group.Places, analyzer.Place{File: fmt.Sprintf("web/g%d_%d.go", i, j), Line: 10, EndLine: 109 - i, Function: "Serve"})
		}
		result.Duplicates.Groups = append(result.Duplicates.Groups, group)
		first := group.Places[0]
		result.Issues = append(result.Issues, &analyzer.Issue{
			Severity: "info", Type: "duplicate_code", File: first.File, Line: first.Line, EndLine: first.EndLine, Function: first.Function,
			Message: "Similar code is in web/other.go:10-109", Value: group.Lines, Threshold: 5, Related: group.Places[1:],
		})
	}
	return result
}

func TestConsoleReporter_Duplicates(t *testing.T) {
	out := render(t, "console", duplicatedResult(t, 12), nil)
	_, section, found := strings.Cut(out, "\nDUPLICATE CODE\n")
	require.True(t, found, out)
	assert.Contains(t, section, "6.3% of the code lines are duplicated (1,512 of 24,060), in 12 groups\n")
	assert.Contains(t, section, "\n1. exact, 100 lines, 7 places\n   web/g0_0.go:10-109\n")
	assert.Contains(t, section, "   web/g0_4.go:10-109\n   and 2 more\n")
	assert.Contains(t, section, "\n10. similar, 91 lines, 2 places\n    web/g9_0.go:10-100\n")
	assert.NotContains(t, section, "11. ", "only the 10 largest")
	assert.Contains(t, out, "Lines: 100 (minimum: 5)")
}

func TestMarkdownReporter_Duplicates(t *testing.T) {
	out := render(t, "markdown", duplicatedResult(t, 12), nil)
	assert.Contains(t, out, "## Duplicate Code\n\n6.3% of the code lines are duplicated (1,512 of 24,060), in 12 groups\n")
	assert.Contains(t, out, "| 2 | similar | 99 | `web/g1_0.go:10-108`<br>`web/g1_1.go:10-108` |\n")
	assert.Contains(t, out, "<br>and 2 more |")
	assert.NotContains(t, out, "| 11 | similar")
}

func TestHTMLReporter_Duplicates(t *testing.T) {
	page := renderDashboard(t, duplicatedResult(t, 12), nil, false)
	_, section, found := strings.Cut(page, `id="duplicates"`)
	require.True(t, found)
	assert.Contains(t, section, "1,512 of 24,060 code lines")
	assert.Contains(t, section, "<code>web/g0_6.go:10-109</code> in <code>Serve</code>", "every place")
	assert.NotContains(t, section, "<code>web/g10_0.go", "only the 10 largest")
	assert.Contains(t, section, `data-detector="duplicate_code"`, "the number of groups links to their issues")
	assert.Contains(t, page, "100 (minimum: 5)")
	assert.Contains(t, page, "Duplicate Code</span>")
}

func TestReporters_WithoutDuplicateGroups(t *testing.T) {
	for text, change := range map[string]func(*analyzer.DuplicateReport){
		"No duplicates with at least 5 lines and 50 tokens.":                                                               func(r *analyzer.DuplicateReport) { r.DuplicatedLines, r.Percent = 0, 0 },
		"6.3% of the code lines are duplicated (1,512 of 24,060), but every group is ignored or outside the changed lines": func(*analyzer.DuplicateReport) {},
	} {
		result := duplicatedResult(t, 0)
		change(result.Duplicates)
		for _, format := range []string{"console", "markdown", "html"} {
			assert.Contains(t, render(t, format, result, nil), text, format)
		}
	}
}

func TestReporters_DuplicatesNotLookedFor(t *testing.T) {
	result := scoredResult(t, scoredFile("web/app.go", 100))
	for _, format := range []string{"console", "markdown", "html"} {
		out := render(t, format, result, nil)
		for _, text := range []string{"DUPLICATE CODE", "## Duplicate Code", `id="duplicates"`} {
			assert.NotContains(t, out, text, format)
		}
	}
	assert.NotContains(t, render(t, "json", result, nil), "duplicate")
}

func TestJSONReporter_Duplicates(t *testing.T) {
	var doc struct {
		Result struct {
			Duplicates map[string]any `json:"duplicates"`
			Issues     []struct {
				Related []map[string]any `json:"related"`
			} `json:"issues"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, "json", duplicatedResult(t, 1), nil)), &doc))
	assert.EqualValues(t, 6.3, doc.Result.Duplicates["percent"])
	group := doc.Result.Duplicates["groups"].([]any)[0].(map[string]any)
	assert.Equal(t, "exact", group["kind"])
	place := map[string]any{"file": "web/g0_1.go", "line": 10.0, "end_line": 109.0, "function": "Serve"}
	assert.Equal(t, place, group["places"].([]any)[1])
	assert.Equal(t, place, doc.Result.Issues[len(doc.Result.Issues)-1].Related[0])
}

func TestSARIFReporter_Duplicates(t *testing.T) {
	var log sarifLog
	require.NoError(t, json.Unmarshal([]byte(render(t, "sarif", duplicatedResult(t, 1), nil)), &log))
	result := log.Runs[0].Results[len(log.Runs[0].Results)-1]
	assert.Equal(t, []string{"duplicate-code", "note"}, []string{result.RuleID, result.Level})
	assert.Equal(t, "Similar code is in web/other.go:10-109 (100 lines)", result.Message.Text)
	assert.Equal(t, sarifRegion{StartLine: 10, EndLine: 109}, result.Locations[0].PhysicalLocation.Region)
	require.Len(t, result.RelatedLocations, 6)
	assert.Equal(t, 1, result.RelatedLocations[0].ID)
	assert.Contains(t, result.RelatedLocations[0].PhysicalLocation.ArtifactLocation.URI, "web/g0_1.go")
}
