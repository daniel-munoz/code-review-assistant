package reporter

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func value(v float64) *float64 { return &v }

// sampleHistory has three runs. Coverage is missing from the second one and
// incomplete in the third.
func sampleHistory() *comparison.History {
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	run := func(i int, commit string, complexity float64, coverage *float64) comparison.Run {
		return comparison.Run{
			ID: commit, Timestamp: at.AddDate(0, 0, i), GitCommit: commit, GitBranch: "feature/<b>",
			Metrics: comparison.RunMetrics{
				AverageComplexity: value(complexity), IssueCount: value(7), Coverage: coverage,
				TotalLines: value(12345), TotalFunctions: value(80),
			},
		}
	}
	runs := []comparison.Run{
		run(0, "aaaaaaaaaaaa", 5, value(40)),
		run(1, "bbbbbbbbbbbb", 4, nil),
		run(2, "cccccccccccc", 3, value(60.25)),
	}
	runs[2].CoverageIncomplete = true
	return comparison.NewComparator(5).NewHistory("/work/project", runs)
}

func renderTrends(t *testing.T, format string, h *comparison.History) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, WriteTrends(&out, format, h))
	return out.String()
}

// lineWith returns the first line that contains text, after collapsing its spaces.
func lineWith(t *testing.T, out, text string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if line = strings.Join(strings.Fields(line), " "); strings.Contains(line, text) {
			return line
		}
	}
	t.Fatalf("no line with %q in:\n%s", text, out)
	return ""
}

func TestWriteTrends_Console(t *testing.T) {
	out := renderTrends(t, "console", sampleHistory())

	assert.Contains(t, lineWith(t, out, "aaaaaaa"), "| aaaaaaa | feature/<b> | 5.00 | 7 | 40.0% | 12,345 | 80")
	assert.Contains(t, lineWith(t, out, "bbbbbbb"), "| 4.00 | 7 | - | 12,345 | 80")
	assert.Contains(t, lineWith(t, out, "ccccccc"), "| 60.2%* |", "incomplete coverage is marked")
	assert.Contains(t, lineWith(t, out, "Avg Complexity |"), "| 5.00 | 3.00 | -2.00 (-40.0%) | ✅ IMPROVING")
	assert.Contains(t, lineWith(t, out, "Coverage |"), "| 40.0% | 60.2% | +20.2 pts (+50.6%) | ✅ IMPROVING")
	assert.Contains(t, lineWith(t, out, "Lines |"), "| 12,345 | 12,345 | 0 (0.0%) | ➡️ STABLE")
	assert.Contains(t, out, "Note: coverage is incomplete in 1 run")
}

func TestWriteTrends_ConsoleTooFewRuns(t *testing.T) {
	c := comparison.NewComparator(5)

	none := renderTrends(t, "console", c.NewHistory("/work/project", nil))
	assert.Contains(t, none, "no stored runs for /work/project")
	assert.NotContains(t, none, "|", "no empty tables")

	one := renderTrends(t, "console", c.NewHistory("/work/project", sampleHistory().Runs[:1]))
	assert.Contains(t, one, "only 1 stored run")
	assert.Contains(t, one, "aaaaaaa")
	assert.NotContains(t, one, "UNKNOWN", "one run has no trend table")
}

func TestWriteTrends_ConsoleUnknownTrend(t *testing.T) {
	h := comparison.NewComparator(5).NewHistory("/work/project", sampleHistory().Runs[:2])
	assert.Contains(t, lineWith(t, renderTrends(t, "console", h), "Coverage |"), "| 40.0% | 40.0% | - | ❓ UNKNOWN")
}

func TestWriteTrends_JSON(t *testing.T) {
	var got comparison.History
	require.NoError(t, json.Unmarshal([]byte(renderTrends(t, "json", sampleHistory())), &got))
	assert.Len(t, got.Runs, 3)
}

func TestWriteTrends_HTML(t *testing.T) {
	out := renderTrends(t, "html", sampleHistory())

	assert.Equal(t, 5, strings.Count(out, "<svg"), "one sparkline per metric")
	assert.Contains(t, out, "feature/&lt;b&gt;")
	assert.NotContains(t, out, "<script", "the page works offline")
	assert.Contains(t, out, "IMPROVING")
	assert.Contains(t, out, "coverage is incomplete in 1 run")

	none := renderTrends(t, "html", comparison.NewComparator(5).NewHistory("/work/project", nil))
	assert.Contains(t, none, "no stored runs")
	assert.NotContains(t, none, "<svg")
}

func TestWriteTrends_UnknownFormat(t *testing.T) {
	err := WriteTrends(&bytes.Buffer{}, "sarif", sampleHistory())
	assert.Contains(t, problem.Line(err), "console, json, html")
}

func TestSparkline(t *testing.T) {
	t.Run("a missing value breaks the line and keeps its place", func(t *testing.T) {
		s := newSparkline([]*float64{value(1), value(2), nil, value(3), nil, value(1)})
		require.Len(t, s.Lines, 1, "single points have no line")
		require.Len(t, s.Points, 4)
		step := s.Points[1].X - s.Points[0].X
		assert.InDelta(t, 2*step, s.Points[2].X-s.Points[1].X, 1e-9)
		assert.Less(t, s.Points[2].Y, s.Points[0].Y, "higher values are drawn higher")
		assert.Equal(t, s.Points[0].Y, s.Points[3].Y)
	})
	t.Run("equal values are a line through the middle", func(t *testing.T) {
		s := newSparkline([]*float64{value(5), value(5)})
		assert.Equal(t, float64(sparkHeight)/2, s.Points[0].Y)
	})
	t.Run("one run", func(t *testing.T) {
		s := newSparkline([]*float64{value(5)})
		require.Len(t, s.Points, 1)
		assert.Equal(t, float64(sparkWidth)/2, s.Points[0].X)
	})
}

func commitHistory(regressions ...comparison.Regression) *comparison.History {
	h := sampleHistory()
	h.Source = comparison.SourceCommits
	h.Regressions = regressions
	for i := range h.Runs {
		h.Runs[i].GitBranch, h.Runs[i].Author, h.Runs[i].Subject = "", "Ann, <b>", `=SUM(1) "x"`
	}
	h.Runs[2].Subject = strings.Repeat("é", 60)
	return h
}

func TestWriteTrends_Commits(t *testing.T) {
	h := commitHistory(
		comparison.Regression{GitCommit: "bbbbbbbbbbbb", Author: "Ann", Subject: "worse", Metric: comparison.MetricComplexity, Before: 4, After: 5, PercentChange: value(25)},
		comparison.Regression{GitCommit: "cccccccccccc", Author: "Bo", Subject: "first issue", Metric: comparison.MetricIssueDensity, After: 0.5},
	)

	out := renderTrends(t, "console", h)
	assert.Contains(t, out, "Commits, oldest first (3)")
	assert.Contains(t, lineWith(t, out, "aaaaaaa"), `| aaaaaaa | Ann, <b> | =SUM(1) "x" | 5.00 | 7`)
	assert.Contains(t, out, "| "+strings.Repeat("é", 49)+"… |")
	assert.Contains(t, out, "Regressions, more than 5% worse than the commit before (2)")
	assert.Contains(t, lineWith(t, out, "worse |"), "| bbbbbbb | Ann | worse | Avg Complexity | 4.00 → 5.00 (+25.0%)")
	assert.True(t, strings.HasSuffix(lineWith(t, out, "first issue"), "| Issues per 1,000 lines | 0.00 → 0.50"))

	page := renderTrends(t, "html", h)
	assert.Contains(t, page, "<h2>Commits</h2>")
	assert.Contains(t, page, `<td class="about">Ann, &lt;b&gt;</td>`)
	assert.Contains(t, page, "<td>Avg Complexity</td><td class=\"num\">4.00 → 5.00 (&#43;25.0%)</td>")
	assert.NotContains(t, page, "Branch")
}

func TestWriteTrends_CommitsWithoutRegressions(t *testing.T) {
	for _, format := range []string{"console", "html"} {
		assert.Contains(t, renderTrends(t, format, commitHistory()), "no commit was found that made complexity", format)
		assert.NotContains(t, renderTrends(t, format, sampleHistory()), "egressions", format)
	}
}

func TestWriteTrends_CSV(t *testing.T) {
	assert.Equal(t, `timestamp,git_commit,git_branch,preset,coverage_incomplete,average_complexity,issue_count,coverage,total_lines,total_functions
2026-03-01T10:00:00Z,aaaaaaaaaaaa,feature/<b>,,false,5,7,40,12345,80
2026-03-02T10:00:00Z,bbbbbbbbbbbb,feature/<b>,,false,4,7,,12345,80
2026-03-03T10:00:00Z,cccccccccccc,feature/<b>,,true,3,7,60.25,12345,80
`, renderTrends(t, "csv", sampleHistory()))

	lines := strings.Split(renderTrends(t, "csv", commitHistory()), "\n")
	assert.Equal(t, "timestamp,git_commit,author,subject,average_complexity,issue_count,coverage,total_lines,total_functions", lines[0])
	assert.Equal(t, `2026-03-01T10:00:00Z,aaaaaaaaaaaa,"Ann, <b>","'=SUM(1) ""x""",5,7,40,12345,80`, lines[1])
}
