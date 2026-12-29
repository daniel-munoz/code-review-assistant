package reporter

import (
	"encoding/json"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func suggestionResult() *analyzer.AnalysisResult {
	result := dashboardResult()
	result.Issues[0].Suggestions = []*analyzer.Suggestion{{
		Type: "split_function", Name: "Split Function",
		Message: "Extract 2 new functions.", Reason: "It leaves Run with 40 lines.",
		Regions: []detectors.Region{{Line: 10, EndLine: 20, Inputs: []string{"a"}, Outputs: []string{"b"}}, {Line: 30, EndLine: 45}},
	}}
	related := make([]analyzer.Place, 5)
	for i := range related {
		related[i] = analyzer.Place{File: "x<y>.go", Line: i + 1, EndLine: i + 9, Function: "G"}
	}
	result.Issues[1].Suggestions = []*analyzer.Suggestion{{
		Type: "introduce_parameter_object", Name: "Introduce Parameter Object",
		Message: "Put my_host_name, b and c in one object.", Reason: "They also go together to G.",
		Regions: []detectors.Region{{Line: 3, EndLine: 3}}, Parameters: []string{"my_host_name", "b", "c"}, Related: related,
	}}
	return result
}

func TestConsoleReporter_Suggestions(t *testing.T) {
	out := render(t, "console", suggestionResult(), nil)
	assert.Contains(t, out, "  Suggestion: Split Function, lines 10-20 and 30-45\n    Extract 2 new functions.\n    Why: it leaves Run with 40 lines.\n\n")
	assert.Contains(t, out, "  Suggestion: Introduce Parameter Object, line 3\n    Put my_host_name, b and c in one object.\n"+
		"    Why: they also go together to G.\n    See: x<y>.go:1, x<y>.go:2, x<y>.go:3 and 2 more\n")
}

func TestMarkdownReporter_Suggestions(t *testing.T) {
	out := render(t, "markdown", suggestionResult(), nil)
	assert.Contains(t, out, "  - **Suggestion:** Split Function, lines 10-20 and 30-45\n    - Extract 2 new functions.\n    - Why: it leaves Run with 40 lines.\n")
	assert.Contains(t, out, "    - See: x&lt;y&gt;.go:1,")
}

func TestHTMLReporter_Suggestions(t *testing.T) {
	html := renderDashboard(t, suggestionResult(), nil, false)
	assert.Regexp(t, `<strong>Suggestion:</strong> Split Function, lines 10-20 and 30-45\s+<div>Extract 2 new functions\.</div><div>Why: it leaves Run with 40 lines\.</div>`, html)
	assert.Contains(t, html, `<div>See: x&lt;y&gt;.go:1,`)
}

func TestJSONReporter_Suggestions(t *testing.T) {
	var doc struct {
		Result struct {
			Issues []struct {
				Suggestions []map[string]any `json:"suggestions"`
			} `json:"issues"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, "json", suggestionResult(), nil)), &doc))
	require.Len(t, doc.Result.Issues[0].Suggestions, 1)
	assert.Equal(t, map[string]any{
		"type": "split_function", "name": "Split Function", "message": "Extract 2 new functions.", "reason": "It leaves Run with 40 lines.",
		"regions": []any{
			map[string]any{"line": 10.0, "end_line": 20.0, "inputs": []any{"a"}, "outputs": []any{"b"}},
			map[string]any{"line": 30.0, "end_line": 45.0},
		},
	}, doc.Result.Issues[0].Suggestions[0])
	var grouped map[string]any
	for _, issue := range doc.Result.Issues[1:] {
		for _, s := range issue.Suggestions {
			grouped = s
		}
	}
	assert.Equal(t, []any{"my_host_name", "b", "c"}, grouped["parameters"])
	assert.Equal(t, map[string]any{"file": "x<y>.go", "line": 1.0, "end_line": 9.0, "function": "G"}, grouped["related"].([]any)[0])
}

func TestSARIFReporter_Suggestions(t *testing.T) {
	var log sarifLog
	require.NoError(t, json.Unmarshal([]byte(render(t, "sarif", suggestionResult(), nil)), &log))
	results := log.Runs[0].Results
	assert.Contains(t, results[0].Message.Text, "Too complex: Run. Suggestion: Split Function, lines 10-20 and 30-45. Extract 2 new functions. It leaves Run with 40 lines.")
	require.Len(t, results[0].RelatedLocations, 2)
	second := results[0].RelatedLocations[1]
	assert.Equal(t, 2, second.ID)
	assert.Equal(t, "Split Function", second.Message.Text)
	assert.Equal(t, "internal/big.go", second.PhysicalLocation.ArtifactLocation.URI)
	assert.Equal(t, sarifRegion{StartLine: 30, EndLine: 45}, second.PhysicalLocation.Region)
	assert.Len(t, results[1].RelatedLocations, 6, "the parameters and the other functions")
}

func TestReporters_WithoutSuggestions(t *testing.T) {
	for _, format := range []string{"console", "markdown", "html", "json", "sarif"} {
		assert.NotContains(t, render(t, format, dashboardResult(), nil), "uggestion", format)
	}
}
