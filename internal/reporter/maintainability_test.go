package reporter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func scoredFile(path string, scores ...float64) *parser.FileMetrics {
	file := &parser.FileMetrics{FilePath: path, TotalLines: 100, CodeLines: 100}
	for i, score := range scores {
		file.Functions = append(file.Functions, &parser.FunctionMetrics{
			Name: fmt.Sprintf("Serve%d", i), StartLine: 7, EndLine: 90, Lines: 84, Complexity: 9, HalsteadVolume: 1234.5, Maintainability: &score,
		})
	}
	return file
}

func scoredResult(t *testing.T, files ...*parser.FileMetrics) *analyzer.AnalysisResult {
	t.Helper()
	cfg := config.Default().Analysis
	cfg.EnableCoverage = false
	result, err := analyzer.NewAnalyzer(&cfg, status.NewSilentReporter(), nil, nil, nil).Analyze(".", files)
	require.NoError(t, err)
	return result
}

func threeScores(t *testing.T) *analyzer.AnalysisResult {
	t.Helper()
	return scoredResult(t, scoredFile("web/low.go", 41.5), scoredFile("web/mixed.go", 80, 100), scoredFile("app.go", 100))
}

func TestConsoleReporter_Maintainability(t *testing.T) {
	out := render(t, "console", threeScores(t), nil)
	assert.Regexp(t, `Maintainability Index\s+77\.2 \(medium\)`, out)
	_, section, found := strings.Cut(out, "\nMAINTAINABILITY\n")
	require.True(t, found, out)
	assert.Contains(t, section, "Overall: 77.2 (medium)")
	assert.Contains(t, section, "Functions: 2 high, 1 medium, 1 low")
	assert.Regexp(t, `1\.\s+Serve0\s+41\.5 \(low\)\s+CC=9\s+84 lines\s+web/low\.go:7`, section)
	assert.Regexp(t, `2\.\s+Serve0\s+80\.0 \(medium\)\s+CC=9\s+84 lines\s+web/mixed\.go:7`, section)
	assert.NotContains(t, section, "Serve1", "it is in the category high")
	assert.NotContains(t, section, "Packages:", "only with --verbose")
	assert.Contains(t, out, "Maintainability: 41 (threshold: 65)")

	verbose := renderVerbose(t, "console", threeScores(t))
	assert.Regexp(t, `web\s+65\.8 \(medium\)\s+2 files`, verbose)
	assert.Regexp(t, `\.\s+100\.0 \(high\)\s+1 file\b`, verbose)
	assert.Contains(t, verbose, "  Maintainability: 90.0 (high)")
}

func TestMarkdownReporter_Maintainability(t *testing.T) {
	out := render(t, "markdown", threeScores(t), nil)
	assert.Contains(t, out, "| Maintainability Index | 77.2 (medium) |")
	assert.Contains(t, out, "## Maintainability\n")
	assert.Contains(t, out, "| High (above 85) | 2 |")
	assert.Contains(t, out, "| Low (below 65) | 1 |")
	assert.Contains(t, out, "| 1 | `Serve0` | 🔴 41.5 (low) | 9 | 84 | `web/low.go:7` |")
	assert.NotContains(t, out, "| `web` |")

	verbose := renderVerbose(t, "markdown", threeScores(t))
	assert.Contains(t, verbose, "| `web` | 65.8 (medium) | 2 |")
	assert.Contains(t, verbose, "- **Maintainability:** 90.0 (high)")
}

func TestReporters_MaintainabilityWithoutLowFunctions(t *testing.T) {
	result := scoredResult(t, scoredFile("app.go", 100))
	for _, format := range []string{"console", "markdown", "html"} {
		assert.Contains(t, render(t, format, result, nil), allMaintainable, format)
	}
}

func TestReporters_WithoutMaintainability(t *testing.T) {
	result := scoredResult(t, scoredFile("empty.go"))
	for _, format := range []string{"console", "markdown", "html"} {
		out := render(t, format, result, nil)
		for _, text := range []string{"MAINTAINABILITY", "Maintainability Index", "## Maintainability", `id="maintainability"`} {
			assert.NotContains(t, out, text, format)
		}
	}
	assert.NotContains(t, strings.ToLower(render(t, "json", result, nil)), "maintainability")
}

func TestHTMLReporter_Maintainability(t *testing.T) {
	page := renderDashboard(t, threeScores(t), nil, false)
	_, section, found := strings.Cut(page, `id="maintainability"`)
	require.True(t, found)
	section, _, _ = strings.Cut(section, "<footer>")
	assert.Contains(t, page, `href="#maintainability"`, "the summary links to the section")
	assert.Contains(t, section, `<span class="maintainability-low">41.5 (low)</span>`)
	assert.Contains(t, section, "<code>web/low.go:7</code>")
	assert.Contains(t, section, `<td data-sort="65.8"><span class="maintainability-medium">65.8 (medium)</span></td>`)
	assert.Regexp(t, `(?s)<code>web/mixed\.go</code></td>\s*<td data-sort="90"><span class="maintainability-high">90\.0 \(high\)`, section)
	assert.Contains(t, section, `data-detector="low_maintainability"`, "the number of low functions links to their issues")
}

func TestJSONReporter_Maintainability(t *testing.T) {
	var doc struct {
		Result struct {
			Files []struct {
				Maintainability float64 `json:"maintainability"`
				Metrics         struct {
					Functions []struct{ Maintainability, HalsteadVolume float64 }
				} `json:"metrics"`
			} `json:"files"`
			Maintainability struct {
				Score     float64        `json:"score"`
				Category  string         `json:"category"`
				Functions map[string]int `json:"functions"`
				Lowest    []struct {
					Function string  `json:"function"`
					Score    float64 `json:"score"`
				} `json:"lowest_functions"`
				Packages []struct {
					Path string `json:"path"`
				} `json:"packages"`
			} `json:"maintainability"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, "json", threeScores(t), nil)), &doc))
	report := doc.Result.Maintainability
	assert.InDelta(t, 77.2, report.Score, 1e-9)
	assert.Equal(t, "medium", report.Category)
	assert.Equal(t, map[string]int{"high": 2, "medium": 1, "low": 1}, report.Functions)
	assert.Equal(t, "Serve0", report.Lowest[0].Function)
	assert.Equal(t, "web", report.Packages[0].Path)
	low := doc.Result.Files[1]
	assert.InDelta(t, 41.5, low.Maintainability, 1e-9)
	assert.InDelta(t, 41.5, low.Metrics.Functions[0].Maintainability, 1e-9)
	assert.InDelta(t, 1234.5, low.Metrics.Functions[0].HalsteadVolume, 1e-9)
}

func TestSARIFReporter_Maintainability(t *testing.T) {
	out := render(t, "sarif", threeScores(t), nil)
	assert.Contains(t, out, `"ruleId": "low-maintainability"`)
	assert.Contains(t, out, "Function has a low maintainability index: Serve0 (41 \\u003c 65)")
	assert.Contains(t, out, "Function has a maintainability index below the configured minimum")
}

func renderVerbose(t *testing.T, format string, result *analyzer.AnalysisResult) string {
	t.Helper()
	cfg := &config.OutputConfig{Format: format, Verbose: true}
	return captureStdout(t, func() {
		r, err := NewReporter(cfg)
		require.NoError(t, err)
		require.NoError(t, r.Report(result, nil))
	})
}
