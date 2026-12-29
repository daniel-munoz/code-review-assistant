package comparison

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
)

// Keys of the metrics that a History follows. They are also the JSON names.
const (
	MetricComplexity = "average_complexity"
	MetricIssues     = "issue_count"
	MetricCoverage   = "coverage"
	MetricLines      = "total_lines"
	MetricFunctions  = "total_functions"
)

// minTrendRuns is how many values a trend needs.
const minTrendRuns = 2

// goal says which direction of a metric is good.
type goal int

const (
	lowerIsBetter goal = iota
	higherIsBetter
	noGoal // a size: growing is neither good nor bad
)

// historyMetrics lists the metrics of a History, in display order.
var historyMetrics = []struct {
	key  string
	goal goal
}{
	{MetricComplexity, lowerIsBetter},
	{MetricIssues, lowerIsBetter},
	{MetricCoverage, higherIsBetter},
	{MetricLines, noGoal},
	{MetricFunctions, noGoal},
}

// MetricKeys returns the keys of the metrics in display order.
func MetricKeys() []string {
	keys := make([]string, len(historyMetrics))
	for i, m := range historyMetrics {
		keys[i] = m.key
	}
	return keys
}

// History is how the metrics of a project changed over its stored runs. Its
// JSON form is documented in the README: only add to it.
type History struct {
	ProjectPath     string                 `json:"project_path"`
	StableThreshold float64                `json:"stable_threshold"`
	Runs            []Run                  `json:"runs"` // Oldest first
	Trends          map[string]MetricTrend `json:"trends"`
	Notes           []string               `json:"notes"` // What to know before trusting the trends

	// Set only by CommitHistory
	Source      string       `json:"source,omitempty"`
	Regressions []Regression `json:"regressions,omitzero"` // Oldest first; not nil, so that JSON has an empty list
}

// Run is one stored run of a History, or one of the commits analyzed for it.
type Run struct {
	ID                 string     `json:"id"`
	Timestamp          time.Time  `json:"timestamp"`
	GitCommit          string     `json:"git_commit"`
	GitBranch          string     `json:"git_branch"`
	Preset             string     `json:"preset"`
	Languages          []string   `json:"languages,omitempty"` // Set only for --language all and --project all
	Projects           []string   `json:"projects,omitempty"`  // Set only for --project all
	CoverageIncomplete bool       `json:"coverage_incomplete"`
	Metrics            RunMetrics `json:"metrics"`

	// Set only for commits
	Author  string      `json:"author,omitempty"`
	Subject string      `json:"subject,omitempty"`
	Changes *RunMetrics `json:"changes,omitempty"` // Since the run before it; nil for the first one
}

// RunMetrics holds the metrics of a run. A nil value was not measured.
type RunMetrics struct {
	AverageComplexity *float64 `json:"average_complexity"`
	IssueCount        *float64 `json:"issue_count"`
	Coverage          *float64 `json:"coverage"`
	TotalLines        *float64 `json:"total_lines"`
	TotalFunctions    *float64 `json:"total_functions"`
}

// Get returns the metric with the given key, nil when it was not measured.
func (m RunMetrics) Get(key string) *float64 {
	return map[string]*float64{
		MetricComplexity: m.AverageComplexity,
		MetricIssues:     m.IssueCount,
		MetricCoverage:   m.Coverage,
		MetricLines:      m.TotalLines,
		MetricFunctions:  m.TotalFunctions,
	}[key]
}

// MetricTrend compares the first and the latest run that measured a metric.
type MetricTrend struct {
	Direction     TrendDirection `json:"-"`              // Written as a lowercase word by MarshalJSON
	Runs          int            `json:"runs"`           // Runs that measured the metric
	First         *float64       `json:"first"`          // Nil when no run measured it
	Latest        *float64       `json:"latest"`         // Nil when no run measured it
	Change        *float64       `json:"change"`         // Nil when the direction is unknown
	PercentChange *float64       `json:"percent_change"` // Also nil when the first value is 0
}

// MarshalJSON adds the direction by name. TrendDirection itself stays a number
// in JSON, which is how --compare reports have always written it.
func (t MetricTrend) MarshalJSON() ([]byte, error) {
	type fields MetricTrend
	return json.Marshal(struct {
		Direction string `json:"direction"`
		fields
	}{strings.ToLower(t.Direction.String()), fields(t)})
}

// History reads the last stored runs of a project, at most last of them, and
// works out the trend of each metric.
func (c *Comparator) History(ctx context.Context, store storage.Storage, projectPath string, last int) (*History, error) {
	list, err := store.List(ctx, projectPath, storage.ListOptions{Limit: last})
	if err != nil {
		return nil, fmt.Errorf("failed to list stored runs: %w", err)
	}

	// The listing can't tell a missing metric from a zero, so read the reports
	runs := make([]Run, 0, len(list))
	for _, meta := range list {
		report, err := store.GetByID(ctx, meta.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to read stored run: %w", err)
		}
		runs = append(runs, NewRun(report))
	}
	slices.Reverse(runs) // List returns the newest first
	return c.NewHistory(projectPath, runs), nil
}

// NewHistory works out the trends of runs, which are ordered oldest first.
func (c *Comparator) NewHistory(projectPath string, runs []Run) *History {
	h := c.newHistory(projectPath, runs)
	h.Notes = h.notes()
	return h
}

func (c *Comparator) newHistory(projectPath string, runs []Run) *History {
	h := &History{
		ProjectPath:     projectPath,
		StableThreshold: c.stableThreshold,
		Runs:            append([]Run{}, runs...),
		Trends:          make(map[string]MetricTrend, len(historyMetrics)),
	}
	for _, m := range historyMetrics {
		h.Trends[m.key] = c.metricTrend(h.Values(m.key), m.goal)
	}
	return h
}

// Values returns a metric's value in each run, nil where it was not measured.
func (h *History) Values(key string) []*float64 {
	values := make([]*float64, len(h.Runs))
	for i, run := range h.Runs {
		values[i] = run.Metrics.Get(key)
	}
	return values
}

// HasTrend reports whether there are enough runs to speak of a trend.
func (h *History) HasTrend() bool { return len(h.Runs) >= minTrendRuns }

// metricTrend compares the first and the last value that were measured.
func (c *Comparator) metricTrend(values []*float64, g goal) MetricTrend {
	measured := slices.DeleteFunc(slices.Clone(values), func(v *float64) bool { return v == nil })
	trend := MetricTrend{Direction: TrendUnknown, Runs: len(measured)}
	if len(measured) == 0 {
		return trend
	}
	trend.First, trend.Latest = measured[0], measured[len(measured)-1]
	if len(measured) < minTrendRuns {
		return trend
	}

	first, latest := *trend.First, *trend.Latest
	change := latest - first
	percent := c.percentChange(int(first*constants.PercentageMultiplier), int(latest*constants.PercentageMultiplier))
	trend.Change = &change
	if first != 0 || latest == 0 {
		trend.PercentChange = &percent
	}
	trend.Direction = c.direction(percent, g)
	return trend
}

// direction is detectTrend for metrics that may have no good direction.
func (c *Comparator) direction(percent float64, g goal) TrendDirection {
	trend := c.detectTrend(percent, g != lowerIsBetter)
	if g == noGoal && trend != TrendStable {
		trend = TrendIncreasing
		if percent < 0 {
			trend = TrendDecreasing
		}
	}
	return trend
}

// NewRun extracts the metrics of a stored report. A zero that stands for "not
// measured" becomes nil.
func NewRun(report *storage.StoredReport) Run {
	run := Run{
		ID:        report.ID,
		Timestamp: report.Timestamp,
		GitCommit: report.GitCommit,
		GitBranch: report.GitBranch,
	}
	result := report.Result
	if result == nil {
		return run
	}

	run.Preset = result.Preset
	run.Languages = languageNames(result)
	run.Projects = projectNames(result)
	run.Metrics.IssueCount = number(len(result.Issues))
	run.Metrics.TotalLines = number(result.TotalLines)
	run.Metrics.TotalFunctions = number(result.TotalFunctions)
	if result.Metrics != nil && result.TotalFunctions > 0 {
		run.Metrics.AverageComplexity = &result.Metrics.AverageComplexity
	}
	if coverageMeasured(result.Coverage) {
		run.Metrics.Coverage = &result.Coverage.AverageCoverage
		run.CoverageIncomplete = result.Coverage.Incomplete != nil
	}
	return run
}

func number(n int) *float64 {
	v := float64(n)
	return &v
}

// coverageMeasured reports whether the average covers at least one package.
// Without one it is 0, for example when no package has tests.
func coverageMeasured(report *analyzer.CoverageReport) bool {
	return report != nil && slices.ContainsFunc(report.Packages, func(p *analyzer.PackageCoverage) bool {
		return p.Error == "" && !p.Skipped
	})
}

// distinct returns the different values that the runs have, in their order.
func (h *History) distinct(value func(Run) string) []string {
	var values []string
	for _, run := range h.Runs {
		if v := value(run); !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	return values
}

// notes explains what limits the trends.
func (h *History) notes() []string {
	notes := []string{}
	switch len(h.Runs) {
	case 0:
		return append(notes, fmt.Sprintf("no stored runs for %s; save them with analyze --save-report, and use the same storage settings here", h.ProjectPath))
	case 1:
		return append(notes, fmt.Sprintf("only 1 stored run for %s; a trend needs at least 2, so save another with analyze --save-report", h.ProjectPath))
	}

	return append(notes, h.mixedRunNotes()...)
}

// mixedRunNotes says where the runs differ in what they measured.
func (h *History) mixedRunNotes() []string {
	var notes []string
	presets := h.distinct(func(run Run) string { return cmp.Or(run.Preset, "none") })
	languages := h.distinct(func(run Run) string { return cmp.Or(strings.Join(run.Languages, ", "), oneLanguage) })
	projects := h.distinct(func(run Run) string { return cmp.Or(strings.Join(run.Projects, ", "), oneProject) })
	incomplete := 0
	for _, run := range h.Runs {
		if run.CoverageIncomplete {
			incomplete++
		}
	}
	if len(presets) > 1 {
		notes = append(notes, fmt.Sprintf("the runs used different presets (%s); the issue trend includes rule changes", strings.Join(presets, ", ")))
	}
	switch {
	case len(projects) > 1:
		notes = append(notes, fmt.Sprintf("the runs cover different projects (%s); the trends include the added or removed files", strings.Join(projects, "; ")))
	case len(languages) > 1:
		notes = append(notes, fmt.Sprintf("the runs cover different languages (%s); the trends include the added or removed files", strings.Join(languages, "; ")))
	}
	if incomplete > 0 {
		runs := "runs"
		if incomplete == 1 {
			runs = "run"
		}
		notes = append(notes, fmt.Sprintf("coverage is incomplete in %d %s (marked *); its trend may not be real", incomplete, runs))
	}
	return notes
}
