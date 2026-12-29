package comparison

import (
	"fmt"
	"slices"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
)

// SourceCommits is the Source of a History made from commits.
const SourceCommits = "commits"

// MetricIssueDensity is the number of issues for each 1,000 lines. The plain
// count grows with the project, so regressions are found with this instead.
const MetricIssueDensity = "issues_per_1000_lines"

const densityLines = 1000

// roundingError keeps 4 to 4.2 from counting as more than 5%.
const roundingError = 1e-9

// Regression is a commit that made a metric worse by more than the stable
// threshold.
type Regression struct {
	GitCommit     string    `json:"git_commit"`
	Timestamp     time.Time `json:"timestamp"`
	Author        string    `json:"author"`
	Subject       string    `json:"subject"`
	Metric        string    `json:"metric"` // MetricComplexity or MetricIssueDensity
	Before        float64   `json:"before"`
	After         float64   `json:"after"`
	PercentChange *float64  `json:"percent_change"` // Nil when the value before was 0
}

// regressionMetrics are the metrics that find regressions. Lower is better.
var regressionMetrics = []struct {
	key, name string
	value     func(RunMetrics) *float64
}{
	{MetricComplexity, "average complexity", func(m RunMetrics) *float64 { return m.AverageComplexity }},
	{MetricIssueDensity, "issues per 1,000 lines", issueDensity},
}

func issueDensity(m RunMetrics) *float64 {
	if m.IssueCount == nil || m.TotalLines == nil || *m.TotalLines == 0 {
		return nil
	}
	density := *m.IssueCount / *m.TotalLines * densityLines
	return &density
}

// AnalyzeCommits returns a Run for each of the commits, in the same order. The
// metrics of a commit without source files are nil.
type AnalyzeCommits func([]git.Commit) ([]Run, error)

// CommitHistory works out how the metrics changed over commits, which are
// newest first as git lists them, and which of them made the metrics worse.
// Between the commits that every picks, it analyzes more only to find the one
// behind a change for the worse.
func (c *Comparator) CommitHistory(projectPath string, commits []git.Commit, every Interval, analyze AnalyzeCommits) (*History, error) {
	w := &commitWalk{commits: slices.Clone(commits), analyze: analyze, runs: map[int]Run{}, comparator: c}
	slices.Reverse(w.commits)

	picked := every.sample(w.commits)
	if err := w.measure(picked...); err != nil {
		return nil, err
	}
	runs := make([]Run, len(picked))
	for i, pos := range picked {
		runs[i] = w.runs[pos]
		if i > 0 {
			runs[i].Changes = runs[i].Metrics.minus(runs[i-1].Metrics)
		}
	}

	h := c.newHistory(projectPath, runs)
	h.Source = SourceCommits
	if err := w.findRegressions(picked); err != nil {
		return nil, err
	}
	h.Regressions = w.regressions
	h.Notes = h.commitNotes()
	if len(picked) < len(commits) {
		h.Notes = append(h.Notes, fmt.Sprintf("only a sample of the commits was analyzed (every %s); regressions that a later commit offset can be missing", every))
	}
	h.Notes = append(h.Notes, w.notes...)
	return h, nil
}

// commitNotes explains what limits the trends of a history of commits.
func (h *History) commitNotes() []string {
	notes := []string{}
	if len(h.Runs) < minTrendRuns {
		notes = append(notes, fmt.Sprintf("only %s was analyzed; a trend needs at least %d", plural(len(h.Runs), "commit"), minTrendRuns))
	}

	empty := 0
	measured := &History{} // Commits without files have no languages or projects either
	for _, run := range h.Runs {
		if run.Metrics.TotalLines == nil {
			empty++
		} else {
			measured.Runs = append(measured.Runs, run)
		}
	}
	verb := "have"
	if empty == 1 {
		verb = "has"
	}
	if empty > 0 {
		notes = append(notes, fmt.Sprintf("%s %s no source files to analyze", plural(empty, "commit"), verb))
	}
	return append(notes, measured.mixedRunNotes()...)
}

// minus returns the change of each metric since before, nil where one of the
// values is missing.
func (m RunMetrics) minus(before RunMetrics) *RunMetrics {
	diff := func(after, before *float64) *float64 {
		if after == nil || before == nil {
			return nil
		}
		d := *after - *before
		return &d
	}
	return &RunMetrics{
		AverageComplexity: diff(m.AverageComplexity, before.AverageComplexity),
		IssueCount:        diff(m.IssueCount, before.IssueCount),
		Coverage:          diff(m.Coverage, before.Coverage),
		TotalLines:        diff(m.TotalLines, before.TotalLines),
		TotalFunctions:    diff(m.TotalFunctions, before.TotalFunctions),
	}
}

// commitWalk finds regressions. Commits are known by their position, oldest
// first, and each one is analyzed at most once.
type commitWalk struct {
	comparator  *Comparator
	commits     []git.Commit
	analyze     AnalyzeCommits
	runs        map[int]Run
	regressions []Regression
	notes       []string
}

// measure analyzes the commits at the positions that have no run yet.
func (w *commitWalk) measure(positions ...int) error {
	var missing []int
	var commits []git.Commit
	for _, pos := range positions {
		if _, done := w.runs[pos]; !done {
			missing = append(missing, pos)
			commits = append(commits, w.commits[pos])
		}
	}
	if len(missing) == 0 {
		return nil
	}
	runs, err := w.analyze(commits)
	if err != nil {
		return err
	}
	for i, pos := range missing {
		w.runs[pos] = runs[i]
	}
	return nil
}

// findRegressions compares each of the picked commits with the one before it.
// A commit without source files is passed over.
func (w *commitWalk) findRegressions(picked []int) error {
	w.regressions = []Regression{}
	last := make([]int, len(regressionMetrics)) // The last position that measured each metric
	for i := range last {
		last[i] = -1
	}
	for _, pos := range picked {
		for i, metric := range regressionMetrics {
			after := metric.value(w.runs[pos].Metrics)
			if after == nil {
				continue
			}
			before := last[i]
			last[i] = pos
			if before < 0 || !w.worse(*metric.value(w.runs[before].Metrics), *after) {
				continue
			}
			if err := w.addRegression(i, before, pos); err != nil {
				return err
			}
		}
	}
	// Between two samples, one metric can lead to an older commit than the other
	slices.SortStableFunc(w.regressions, func(a, b Regression) int { return w.position(a) - w.position(b) })
	return nil
}

func (w *commitWalk) position(r Regression) int {
	return slices.IndexFunc(w.commits, func(c git.Commit) bool { return c.Hash == r.GitCommit })
}

// worse reports whether the change is over the stable threshold.
func (w *commitWalk) worse(before, after float64) bool {
	if before == 0 {
		return after > 0
	}
	return percentOf(before, after) > w.comparator.stableThreshold+roundingError
}

func percentOf(before, after float64) float64 {
	return (after - before) / before * constants.PercentageMultiplier
}

// addRegression records the commit between two positions that made the metric
// worse, or a note when it was many small changes.
func (w *commitWalk) addRegression(metricIndex, from, to int) error {
	metric := regressionMetrics[metricIndex]
	value := func(pos int) *float64 { return metric.value(w.runs[pos].Metrics) }

	low, high := from, to
	for high-low > 1 {
		middle, err := w.middle(low, high, value)
		if err != nil {
			return err
		}
		if middle < 0 {
			break // Nothing in between was measured
		}
		// Go on with the half that got worse the most
		if *value(middle)-*value(low) >= *value(high)-*value(middle) {
			high = middle
		} else {
			low = middle
		}
	}

	before, after := *value(low), *value(high)
	if !w.worse(before, after) {
		w.notes = append(w.notes, fmt.Sprintf("%s got %.1f%% worse from %s to %s, but the search between them found no single commit behind it; run without --every to see each one",
			metric.name, percentOf(*value(from), *value(to)), shortHash(w.commits[from]), shortHash(w.commits[to])))
		return nil
	}
	commit := w.commits[high]
	r := Regression{
		GitCommit: commit.Hash, Timestamp: commit.Time, Author: commit.Author, Subject: commit.Subject,
		Metric: metric.key, Before: before, After: after,
	}
	if before != 0 {
		percent := percentOf(before, after)
		r.PercentChange = &percent
	}
	w.regressions = append(w.regressions, r)
	return nil
}

// middle returns the measured position between low and high that is closest to
// their middle, or -1 when there is none.
func (w *commitWalk) middle(low, high int, value func(int) *float64) (int, error) {
	center := low + (high-low)/2
	for distance := 0; distance < high-low; distance++ {
		for _, pos := range []int{center - distance, center + distance} {
			if pos <= low || pos >= high {
				continue
			}
			if err := w.measure(pos); err != nil {
				return 0, err
			}
			if value(pos) != nil {
				return pos, nil
			}
		}
	}
	return -1, nil
}

const shortHashLen = 7

func shortHash(c git.Commit) string { return c.Hash[:min(len(c.Hash), shortHashLen)] }
