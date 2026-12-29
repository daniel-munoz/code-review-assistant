package reporter

import (
	"fmt"
	"html/template"
	"io"
	"path/filepath"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
)

// Size of a sparkline, and the room its end points need inside it.
const (
	sparkWidth   = 240
	sparkHeight  = 56
	sparkPadding = 6

	// The middle, and the area that values are drawn in
	sparkMidX   = sparkWidth / 2.0
	sparkMidY   = sparkHeight / 2.0
	sparkInnerW = sparkWidth - 2*sparkPadding
	sparkInnerH = sparkHeight - 2*sparkPadding
)

// sparkline is a small line chart of one metric, drawn as inline SVG so that
// the page needs no scripts or downloads.
type sparkline struct {
	Lines  []string // The "points" of one polyline per unbroken series of values
	Points []sparkPoint
}

type sparkPoint struct {
	X, Y  float64
	Index int // Of the run
}

// newSparkline places values evenly from left to right. A nil value leaves a
// gap, so the line never suggests a value that nobody measured.
func newSparkline(values []*float64) sparkline {
	lo, hi := valueRange(values)
	var s sparkline
	var line []string
	endLine := func() {
		if len(line) > 1 {
			s.Lines = append(s.Lines, strings.Join(line, " "))
		}
		line = nil
	}
	for i, v := range values {
		if v == nil {
			endLine()
			continue
		}
		p := sparkPoint{X: sparkMidX, Y: sparkMidY, Index: i}
		if len(values) > 1 {
			p.X = sparkPadding + float64(i)/float64(len(values)-1)*sparkInnerW
		}
		if hi > lo {
			p.Y = sparkHeight - sparkPadding - (*v-lo)/(hi-lo)*sparkInnerH
		}
		s.Points = append(s.Points, p)
		line = append(line, fmt.Sprintf("%.1f,%.1f", p.X, p.Y))
	}
	endLine()
	return s
}

// valueRange returns the smallest and largest value, ignoring missing ones.
func valueRange(values []*float64) (lo, hi float64) {
	first := true
	for _, v := range values {
		if v == nil {
			continue
		}
		if first {
			lo, hi, first = *v, *v, false
		}
		lo, hi = min(lo, *v), max(hi, *v)
	}
	return lo, hi
}

// trendCard is the summary of one metric.
type trendCard struct {
	Label, Latest, First, Change string
	Direction                    comparison.TrendDirection
	Class                        string
	Spark                        sparkline
	Tips                         []string // By run
	LastPoint                    int      // Index in Spark.Points, -1 when there are none
}

type trendRow struct {
	Date, Commit, FullCommit string
	About, Values            []string // About goes under trendsPage.About
}

type regressionRow struct {
	Date, Commit, FullCommit, Author, Subject, Metric, Change string
}

type trendsPage struct {
	Title, ProjectPath string
	Threshold          float64
	Width, Height      int
	Notes, Labels      []string
	Cards              []trendCard
	RunsTitle          string
	About              []string   // Columns that describe a run
	Rows               []trendRow // Newest first

	Regressions   []regressionRow // Newest first
	NoRegressions string          // Shown when a check found none; empty for stored runs
}

func newTrendsPage(h *comparison.History) trendsPage {
	page := trendsPage{
		Title: filepath.Base(h.ProjectPath), ProjectPath: h.ProjectPath,
		Threshold: h.StableThreshold, Notes: h.Notes, Width: sparkWidth, Height: sparkHeight,
	}
	about := aboutRuns(h)
	page.RunsTitle, page.About = about.title, about.columns
	for _, key := range comparison.MetricKeys() {
		page.Labels = append(page.Labels, metricLabels[key])
		if len(h.Runs) > 0 {
			page.Cards = append(page.Cards, newTrendCard(h, key))
		}
	}
	for i := len(h.Runs) - 1; i >= 0; i-- {
		run := h.Runs[i]
		page.Rows = append(page.Rows, trendRow{
			Date: run.Timestamp.Format(trendTimeLayout), Commit: shortCommit(run.GitCommit), FullCommit: run.GitCommit,
			About: about.values(run), Values: runValues(run),
		})
	}
	for i := len(h.Regressions) - 1; i >= 0; i-- {
		r := h.Regressions[i]
		page.Regressions = append(page.Regressions, regressionRow{
			Date: r.Timestamp.Format(trendTimeLayout), Commit: shortCommit(r.GitCommit), FullCommit: r.GitCommit,
			Author: orNoValue(r.Author), Subject: shorten(r.Subject), Metric: regressionLabels[r.Metric], Change: formatRegression(r),
		})
	}
	if h.Source == comparison.SourceCommits && h.HasTrend() && len(h.Regressions) == 0 {
		page.NoRegressions = noRegressions(h)
	}
	return page
}

func newTrendCard(h *comparison.History, key string) trendCard {
	t := h.Trends[key]
	card := trendCard{
		Label: metricLabels[key], Latest: formatMetric(key, t.Latest), First: formatMetric(key, t.First),
		Change: formatTrendChange(key, t), Direction: t.Direction, Class: trendClass(t.Direction),
		Spark: newSparkline(h.Values(key)),
	}
	for _, run := range h.Runs {
		card.Tips = append(card.Tips, fmt.Sprintf("%s\n%s · %s", formatMetric(key, run.Metrics.Get(key)),
			run.Timestamp.Format(trendTimeLayout), shortCommit(run.GitCommit)))
	}
	card.LastPoint = len(card.Spark.Points) - 1
	return card
}

func writeTrendsHTML(w io.Writer, h *comparison.History) error {
	if err := trendsTemplate.Execute(w, newTrendsPage(h)); err != nil {
		return fmt.Errorf("failed to write the trends page: %w", err)
	}
	return nil
}

var trendsTemplate = template.Must(template.New("trends").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Metric trends - {{.Title}}</title>
<style>
:root {
  color-scheme: light dark;
  --page: #f6f6f5; --surface: #ffffff; --text: #191919; --muted: #666666; --border: #e2e2e0;
  --series: #257de0; --good: #006c10; --bad: #b42324;
}
@media (prefers-color-scheme: dark) {
  :root {
    --page: #101010; --surface: #191919; --text: #efefef; --muted: #9c9c9c; --border: #333333;
    --series: #338ced; --good: #0aac23; --bad: #eb6263;
  }
}
* { box-sizing: border-box; }
body { margin: 0; padding: 32px 24px; background: var(--page); color: var(--text); font: 15px/1.5 system-ui, sans-serif; }
main { max-width: 1120px; margin: 0 auto; }
h1 { margin: 0; font-size: 24px; }
h2 { margin: 32px 0 12px; font-size: 17px; }
p { margin: 4px 0; }
.muted { color: var(--muted); overflow-wrap: anywhere; }
.note { margin-top: 12px; padding: 10px 14px; background: var(--surface); border: 1px solid var(--border); border-radius: 8px; overflow-wrap: anywhere; }
.cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(205px, 1fr)); gap: 16px; margin: 24px 0 12px; }
.card { padding: 16px; background: var(--surface); border: 1px solid var(--border); border-radius: 8px; }
.latest { font-size: 28px; font-weight: 600; line-height: 1.3; }
.trend { font-weight: 600; font-size: 13px; }
.trend-improving { color: var(--good); }
.trend-worsening { color: var(--bad); }
svg { display: block; width: 100%; height: auto; margin: 10px 0; overflow: visible; }
polyline { fill: none; stroke: var(--series); stroke-width: 2; stroke-linejoin: round; stroke-linecap: round; }
.dot { fill: var(--series); }
.hit { fill: transparent; }
.hit:hover { fill: var(--series); fill-opacity: 0.25; }
.scroll { overflow-x: auto; background: var(--surface); border: 1px solid var(--border); border-radius: 8px; }
table { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
th, td { padding: 8px 14px; text-align: left; white-space: nowrap; }
th { color: var(--muted); font-size: 13px; font-weight: 600; }
tbody td { border-top: 1px solid var(--border); }
.num { text-align: right; }
.about { white-space: normal; min-width: 110px; overflow-wrap: anywhere; }
</style>
</head>
<body>
<main>
<h1>Metric trends: {{.Title}}</h1>
<p class="muted">{{.ProjectPath}}</p>
{{range .Notes}}<p class="note">Note: {{.}}</p>
{{end}}
{{- if .Cards}}<div class="cards">
{{- range $card := .Cards}}
<section class="card">
<div class="muted">{{.Label}}</div>
<div class="latest">{{.Latest}}</div>
<div class="trend {{.Class}}">{{.Direction.Icon}} {{.Direction}}</div>
<svg viewBox="0 0 {{$.Width}} {{$.Height}}" role="img" aria-label="{{.Label}} from {{.First}} to {{.Latest}}">
{{- range .Spark.Lines}}
<polyline points="{{.}}"/>
{{- end}}
{{- range $i, $p := .Spark.Points}}
<circle class="dot" cx="{{printf "%.1f" .X}}" cy="{{printf "%.1f" .Y}}" r="{{if eq $i $card.LastPoint}}4{{else}}2{{end}}"/>
<circle class="hit" cx="{{printf "%.1f" .X}}" cy="{{printf "%.1f" .Y}}" r="9"><title>{{index $card.Tips .Index}}</title></circle>
{{- end}}
</svg>
<div class="muted">From {{.First}}, change {{.Change}}</div>
</section>
{{- end}}
</div>
<p class="muted">A trend compares the first and the latest run that measured the metric. Changes within {{.Threshold}}% are stable.</p>
{{if .Regressions}}<h2>Regressions</h2>
<p class="muted">Commits that made a metric more than {{.Threshold}}% worse than the commit before.</p>
<div class="scroll">
<table>
<thead><tr><th>Date</th><th>Commit</th><th>Author</th><th>Subject</th><th>Metric</th><th class="num">Change</th></tr></thead>
<tbody>
{{- range .Regressions}}
<tr><td>{{.Date}}</td><td title="{{.FullCommit}}">{{.Commit}}</td><td class="about">{{.Author}}</td><td class="about">{{.Subject}}</td><td>{{.Metric}}</td><td class="num">{{.Change}}</td></tr>
{{- end}}
</tbody>
</table>
</div>
{{else if .NoRegressions}}<h2>Regressions</h2>
<p>None: {{.NoRegressions}}.</p>
{{end -}}
<h2>{{.RunsTitle}}</h2>
<div class="scroll">
<table>
<thead><tr><th>Date</th><th>Commit</th>{{range .About}}<th>{{.}}</th>{{end}}{{range .Labels}}<th class="num">{{.}}</th>{{end}}</tr></thead>
<tbody>
{{- range .Rows}}
<tr><td>{{.Date}}</td><td title="{{.FullCommit}}">{{.Commit}}</td>{{range .About}}<td class="about">{{.}}</td>{{end}}{{range .Values}}<td class="num">{{.}}</td>{{end}}</tr>
{{- end}}
</tbody>
</table>
</div>
{{end -}}
</main>
</body>
</html>
`))
