package reporter

import (
	"cmp"
	"path/filepath"
	"slices"
	"unicode/utf8"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
)

// The size of the hotspot chart, and the plot in it.
const (
	hotspotChartWidth  = 900
	hotspotChartHeight = 380
	hotspotPlotLeft    = 70
	hotspotPlotRight   = hotspotChartWidth - 20
	hotspotPlotTop     = 20
	hotspotPlotBottom  = hotspotChartHeight - 55

	hotspotDotRadius = 5.0
)

// The size of the labels next to dots. The width is an estimate, since only
// the browser knows the font.
const (
	maxHotspotLabels       = 5
	hotspotLabelGap        = 9.0
	hotspotLabelHeight     = 14.0
	hotspotLabelCharacters = 6.8 // Width of one
)

// maxHotspotDots keeps the report small for large projects.
const maxHotspotDots = 500

// HotspotChart is a scatter chart of the files, by commits and complexity. The
// template draws it as SVG, so that it also works without Chart.js.
type HotspotChart struct {
	Width, Height            int
	Left, Right, Top, Bottom float64
	XTicks, YTicks           []ChartTick
	Dots                     []HotspotDot // The highest score last, on top of the others
	Labels                   []HotspotLabel
	Hidden                   int // Files with low scores that were left out
}

// ChartTick is a number on an axis.
type ChartTick struct {
	At    float64
	Value int
}

// HotspotDot is one file.
type HotspotDot struct {
	X, Y   float64
	Listed bool // Also in the table
	analyzer.HotspotFile
}

// HotspotLabel is the name of a file next to its dot.
type HotspotLabel struct {
	X, Y   float64
	Anchor string // As in the SVG attribute text-anchor
	Text   string
}

// newHotspotChart returns nil if no file has a score.
func newHotspotChart(result *analyzer.AnalysisResult) *HotspotChart {
	if result.Hotspots == nil || len(result.Hotspots.TopFiles) == 0 {
		return nil
	}
	chart := &HotspotChart{
		Width: hotspotChartWidth, Height: hotspotChartHeight,
		Left: hotspotPlotLeft, Right: hotspotPlotRight, Top: hotspotPlotTop, Bottom: hotspotPlotBottom,
	}
	chart.addDots(result)
	chart.place()
	chart.addLabels(result.Hotspots.TopFiles)
	return chart
}

// addDots adds the files with the highest scores.
func (c *HotspotChart) addDots(result *analyzer.AnalysisResult) {
	listed := map[string]bool{}
	for _, file := range result.Hotspots.TopFiles {
		listed[file.Path] = true
	}
	for _, file := range result.Files {
		if file.Hotspot != nil && file.Hotspot.Score > 0 {
			c.Dots = append(c.Dots, HotspotDot{
				Listed:      listed[file.Path],
				HotspotFile: analyzer.HotspotFile{Path: file.Path, FileHotspot: *file.Hotspot, Commits: file.Churn.Commits},
			})
		}
	}
	slices.SortStableFunc(c.Dots, func(a, b HotspotDot) int { return cmp.Compare(a.Score, b.Score) })
	c.Hidden = max(len(c.Dots)-maxHotspotDots, 0)
	c.Dots = c.Dots[c.Hidden:]
}

// place works out the axes, and where the dots go.
func (c *HotspotChart) place() {
	commits, complexity := 0, 0
	for _, dot := range c.Dots {
		commits, complexity = max(commits, dot.Commits), max(complexity, dot.Complexity)
	}
	xs, ys := axisTicks(commits), axisTicks(complexity)
	x := func(value int) float64 { return c.Left + (c.Right-c.Left)*float64(value)/float64(xs[len(xs)-1]) }
	y := func(value int) float64 { return c.Bottom - (c.Bottom-c.Top)*float64(value)/float64(ys[len(ys)-1]) }
	for _, value := range xs {
		c.XTicks = append(c.XTicks, ChartTick{At: x(value), Value: value})
	}
	for _, value := range ys {
		c.YTicks = append(c.YTicks, ChartTick{At: y(value), Value: value})
	}
	for i := range c.Dots {
		c.Dots[i].X, c.Dots[i].Y = x(c.Dots[i].Commits), y(c.Dots[i].Complexity)
	}
}

// roundSteps are the distances between the numbers on an axis, up to a power of 10.
var roundSteps = []int{1, 2, 5}

// axisTicks returns round numbers from 0 to the highest value or just above it.
func axisTicks(highest int) []int {
	const mostSteps, base = 5, 10
	step := roundSteps[0]
	for i, scale := 0, 1; step*mostSteps < highest; i++ {
		if i == len(roundSteps) {
			i, scale = 0, scale*base
		}
		step = roundSteps[i] * scale
	}
	ticks := []int{0}
	for last := 0; last < highest; {
		last += step
		ticks = append(ticks, last)
	}
	return ticks
}

// addLabels names the first files of the list, where there is room.
func (c *HotspotChart) addLabels(top []*analyzer.HotspotFile) {
	type box struct{ left, right, y float64 }
	var taken []box
	dots := map[string]HotspotDot{}
	for _, dot := range c.Dots {
		dots[dot.Path] = dot
	}
	for _, file := range top[:min(len(top), maxHotspotLabels)] {
		dot := dots[file.Path]
		text := filepath.Base(file.Path)
		width := float64(utf8.RuneCountInString(text)) * hotspotLabelCharacters
		label := HotspotLabel{X: dot.X + hotspotLabelGap, Y: dot.Y, Anchor: "start", Text: text}
		area := box{left: label.X, right: label.X + width, y: dot.Y}
		if area.right > c.Right {
			label.X, label.Anchor = dot.X-hotspotLabelGap, "end"
			area.left, area.right = label.X-width, label.X
		}
		covers := func(b box) bool {
			return area.left < b.right && b.left < area.right && max(area.y-b.y, b.y-area.y) < hotspotLabelHeight
		}
		if !slices.ContainsFunc(taken, covers) {
			taken = append(taken, area)
			c.Labels = append(c.Labels, label)
		}
	}
}
