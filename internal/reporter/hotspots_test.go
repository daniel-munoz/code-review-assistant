package reporter

import (
	"fmt"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func changedFile(path string, commits, complexity int) *analyzer.FileAnalysis {
	return &analyzer.FileAnalysis{
		Path: path, Churn: &analyzer.FileChurn{Commits: commits},
		Metrics: &parser.FileMetrics{TotalLines: 100, Functions: []*parser.FunctionMetrics{{Name: "Serve", Complexity: complexity}}},
	}
}

func hotspotResult(files ...*analyzer.FileAnalysis) *analyzer.AnalysisResult {
	result := churnResult()
	result.Files = files
	cfg := config.Default().Analysis
	analyzer.AddHotspots([]analyzer.HotspotPart{{Result: result, Config: &cfg}}, &cfg)
	return result
}

func threeFiles() *analyzer.AnalysisResult {
	return hotspotResult(changedFile("web/hot.go", 9, 1200), changedFile("web/mild.go", 3, 6), changedFile("web/still.go", 0, 7))
}

const splitServe = "Split up Serve (complexity 1200, limit 10)."

func TestConsoleReporter_Hotspots(t *testing.T) {
	out := render(t, "console", threeFiles(), nil)
	start := strings.Index(out, "HOTSPOTS (3 files ranked)")
	require.GreaterOrEqual(t, start, 0, out)
	section := out[start:]
	assert.Regexp(t, `1\.\s+web/hot\.go\s+100\.0\s+#1 \(9 commits\)\s+#1 \(1,200\)`, section)
	assert.Contains(t, section, "1. "+splitServe)
	assert.Regexp(t, `2\.\s+web/mild\.go\s+4\.1\s+#2 \(3 commits\)\s+#3 \(6\)`, section)
	assert.NotContains(t, section, "web/still.go", "it didn't change")
	assert.Contains(t, out, "Score: 100 (threshold: 50)")

	assert.NotContains(t, render(t, "console", churnResult(), nil), "HOTSPOTS")
}

func TestMarkdownReporter_Hotspots(t *testing.T) {
	out := render(t, "markdown", threeFiles(), nil)
	assert.Contains(t, out, "## Hotspots (3 files ranked)")
	assert.Contains(t, out, "| 1 | `web/hot.go` | 100.0 | #1 (9 commits) | #1 (1,200) | "+splitServe+" |")
	assert.Contains(t, out, "**Score:** 100 (threshold: 50)")

	assert.NotContains(t, render(t, "markdown", churnResult(), nil), "Hotspots")
}

func TestHotspotBasis(t *testing.T) {
	assert.Equal(t, "1 file ranked", hotspotBasis(&analyzer.HotspotReport{ChurnWeight: 1, ComplexityWeight: 1, FilesRanked: 1}))
	assert.Equal(t, "1,200 files ranked, churn weight 2, complexity weight 0.5",
		hotspotBasis(&analyzer.HotspotReport{ChurnWeight: 2, ComplexityWeight: 0.5, FilesRanked: 1200}))
}

func TestReporters_WithoutHotspots(t *testing.T) {
	result := hotspotResult(changedFile("still.go", 0, 7))
	for _, format := range []string{"console", "markdown", "html"} {
		assert.Contains(t, render(t, format, result, nil), noHotspots, format)
	}
	assert.NotContains(t, renderDashboard(t, result, nil, false), "hotspot-chart\"")
}

func TestReporters_FileDetailsHaveTheHotspotScore(t *testing.T) {
	result := threeFiles()
	out := captureStdout(t, func() { NewConsoleReporter(nil).printFileDetails(result.Files) })
	assert.Contains(t, out, "Hotspot Score: 100.0 (churn #1, complexity #1)")

	var markdown strings.Builder
	mr := NewMarkdownReporter(nil)
	mr.output = &markdown
	mr.writeFileDetails(result.Files)
	assert.Contains(t, markdown.String(), "- **Hotspot Score:** 100.0 (churn #1, complexity #1)")
}

func TestHTMLReporter_Hotspots(t *testing.T) {
	html := renderDashboard(t, threeFiles(), nil, false)
	start := strings.Index(html, `id="hotspots"`)
	require.Positive(t, start)
	section := html[start:]
	section = section[:strings.Index(section, "</details>")]
	assert.Contains(t, section, `<td data-sort="100">100.0</td>`)
	assert.Contains(t, section, `<td class="hotspot-number" data-sort="1">#1 (9 commits)</td>`)
	assert.Contains(t, section, splitServe)
	assert.Equal(t, 2, strings.Count(section, "<circle class=\"hotspot-dot"), "one for each file that changed")
	assert.Contains(t, section, "<title>web/hot.go&#10;", "names every dot")
	card := statCardTag(t, html, "Hotspot Issues")
	assert.Contains(t, card, `data-detector="hotspot"`)
	assert.Contains(t, html, "Hotspot (1)", "a choice in the detector filter")

	assert.NotContains(t, renderDashboard(t, churnResult(), nil, false), `id="hotspots"`)
}

func TestHTMLReporter_HotspotsOfEachLanguage(t *testing.T) {
	golang, python := threeFiles(), hotspotResult(changedFile("app.py", 0, 3))
	combined := analyzer.CombineLanguages("/p", []analyzer.LanguageResult{
		{Language: "go", DisplayName: "Go", Result: golang}, {Language: "python", DisplayName: "Python", Result: python},
	})
	html := renderDashboard(t, combined, nil, false)
	section := html[strings.Index(html, `id="hotspots"`):]
	section = section[:strings.Index(section, "</details>")]
	assert.Equal(t, 2, strings.Count(section, `class="hotspot-chart"`), "for all and for Go")
	assert.Equal(t, 1, strings.Count(section, noHotspots))
}

func TestHotspotChart(t *testing.T) {
	assert.Nil(t, newHotspotChart(churnResult()), "not measured")

	chart := newHotspotChart(threeFiles())
	require.Len(t, chart.Dots, 2)
	mild, hot := chart.Dots[0], chart.Dots[1] // The hottest last, on top of the others
	assert.Equal(t, "web/hot.go", hot.Path)
	assert.True(t, hot.Listed)
	assert.Greater(t, hot.X, mild.X, "more commits, further right")
	assert.Less(t, hot.Y, mild.Y, "more complexity, further up")
	for _, dot := range chart.Dots {
		assert.True(t, dot.X >= chart.Left && dot.X <= chart.Right && dot.Y >= chart.Top && dot.Y <= chart.Bottom, dot)
	}
	require.NotEmpty(t, chart.Labels)
	assert.Equal(t, "hot.go", chart.Labels[0].Text)
}

func TestHotspotChart_LeavesOutTheColdestOfManyFiles(t *testing.T) {
	var files []*analyzer.FileAnalysis
	for i := range maxHotspotDots + 5 {
		files = append(files, changedFile(fmt.Sprintf("f%d.go", i), i+1, 5))
	}
	chart := newHotspotChart(hotspotResult(files...))
	assert.Len(t, chart.Dots, maxHotspotDots)
	assert.Equal(t, 5, chart.Hidden)
	assert.Equal(t, "f5.go", chart.Dots[0].Path)
	listed := 0
	for _, dot := range chart.Dots {
		if dot.Listed {
			listed++
		}
	}
	assert.Equal(t, 10, listed)
}

// Labels that would cover each other are left out; the hottest file wins.
func TestHotspotChart_LabelsDontOverlap(t *testing.T) {
	chart := newHotspotChart(hotspotResult(changedFile("a.go", 5, 50), changedFile("b.go", 5, 50), changedFile("c.go", 1, 10)))
	var names []string
	for _, label := range chart.Labels {
		names = append(names, label.Text)
	}
	assert.Equal(t, []string{"a.go", "c.go"}, names)
}

func TestAxisTicks(t *testing.T) {
	for highest, want := range map[int][]int{
		1: {0, 1}, 3: {0, 1, 2, 3}, 11: {0, 5, 10, 15}, 40: {0, 10, 20, 30, 40}, 273: {0, 100, 200, 300}, 1200: {0, 500, 1000, 1500},
	} {
		assert.Equal(t, want, axisTicks(highest), highest)
	}
}

func TestSARIFReporter_Hotspots(t *testing.T) {
	_, ok := sarifRuleCatalog["hotspot"]
	require.True(t, ok)
	for _, issue := range threeFiles().Issues {
		if issue.Type == "hotspot" {
			assert.Equal(t, "File is a hotspot: 9 commits changed it, and its functions have a total complexity of 1200 (100 > 50)", sarifMessageText(issue))
			return
		}
	}
	t.Fatal("no hotspot issue")
}
