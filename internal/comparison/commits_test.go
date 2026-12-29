package comparison

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// point is a commit's metrics. The zero value has no source files.
type point struct {
	complexity    float64
	issues, lines int
}

// fakeCommits has one commit a day for each point, oldest first in points and
// newest first in commits, as git lists them.
type fakeCommits struct {
	commits  []git.Commit
	points   map[string]point
	analyzed []string
}

func newFakeCommits(points ...point) *fakeCommits {
	f := &fakeCommits{points: map[string]point{}}
	for i, p := range points {
		c := git.Commit{
			Hash: fmt.Sprintf("c%d", i), Author: "Ann", Subject: fmt.Sprintf("change %d", i),
			Time: time.Date(2026, 1, 1+i, 12, 0, 0, 0, time.UTC),
		}
		f.commits = append([]git.Commit{c}, f.commits...)
		f.points[c.Hash] = p
	}
	return f
}

func (f *fakeCommits) analyze(commits []git.Commit) ([]Run, error) {
	var runs []Run
	for _, c := range commits {
		f.analyzed = append(f.analyzed, c.Hash)
		run := Run{ID: c.Hash, GitCommit: c.Hash, Timestamp: c.Time, Author: c.Author, Subject: c.Subject}
		if p := f.points[c.Hash]; p != (point{}) {
			run.Metrics = RunMetrics{AverageComplexity: &p.complexity, IssueCount: number(p.issues), TotalLines: number(p.lines), TotalFunctions: number(10)}
		}
		runs = append(runs, run)
	}
	return runs, nil
}

func (f *fakeCommits) history(t *testing.T, every Interval) *History {
	t.Helper()
	h, err := NewComparator(5).CommitHistory("/work/project", f.commits, every, f.analyze)
	require.NoError(t, err)
	return h
}

func ids(runs []Run) []string {
	var list []string
	for _, run := range runs {
		list = append(list, run.ID)
	}
	return list
}

// found lists the regressions as "commit metric".
func found(h *History) []string {
	list := []string{}
	for _, r := range h.Regressions {
		list = append(list, r.GitCommit+" "+r.Metric)
	}
	return list
}

func TestCommitHistory(t *testing.T) {
	f := newFakeCommits(point{4, 10, 1000}, point{4, 10, 1000}, point{4.4, 11, 1100}, point{4.4, 30, 1100})
	h := f.history(t, Interval{})

	assert.Equal(t, "commits", h.Source)
	assert.Equal(t, []string{"c0", "c1", "c2", "c3"}, ids(h.Runs), "oldest first")
	assert.Nil(t, h.Runs[0].Changes)
	assert.InDelta(t, 0.4, *h.Runs[2].Changes.AverageComplexity, 1e-9)
	assert.Equal(t, 100.0, *h.Runs[2].Changes.TotalLines)
	assert.Nil(t, h.Runs[2].Changes.Coverage)
	assert.Equal(t, TrendWorsening, h.Trends[MetricComplexity].Direction)
	assert.Empty(t, h.Notes)

	require.Equal(t, []string{"c2 average_complexity", "c3 issues_per_1000_lines"}, found(h))
	r := h.Regressions[1]
	assert.Equal(t, "Ann", r.Author)
	assert.Equal(t, "change 3", r.Subject)
	assert.InDelta(t, 10, r.Before, 1e-9)
	assert.InDelta(t, 27.27, r.After, 0.01)
	assert.InDelta(t, 172.7, *r.PercentChange, 0.1)
}

func TestCommitHistory_Regressions(t *testing.T) {
	tests := []struct {
		name   string
		points []point
		want   []string
	}{
		{"more issues in more code", []point{{4, 10, 1000}, {4, 20, 2000}}, []string{}},
		{"exactly the threshold", []point{{4, 100, 1000}, {4.2, 105, 1000}}, []string{}},
		{"just over the threshold", []point{{4, 100, 1000}, {4.21, 106, 1000}}, []string{"c1 average_complexity", "c1 issues_per_1000_lines"}},
		{"better", []point{{4, 100, 1000}, {3, 50, 1000}}, []string{}},
		{"the first issues", []point{{4, 0, 1000}, {4, 1, 1000}}, []string{"c1 issues_per_1000_lines"}},
		{"across a commit without source files", []point{{4, 10, 1000}, {}, {5, 10, 1000}}, []string{"c2 average_complexity"}},
		{"the first commit with source files", []point{{}, {4, 10, 1000}}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, found(newFakeCommits(tt.points...).history(t, Interval{})))
		})
	}
	h := newFakeCommits(point{4, 0, 1000}, point{4, 1, 1000}).history(t, Interval{})
	assert.Nil(t, h.Regressions[0].PercentChange, "there is no percentage of a change from zero")
}

func flat(n int, p point) []point {
	points := make([]point, n)
	for i := range points {
		points[i] = p
	}
	return points
}

func TestCommitHistory_SampledRegressionIsNarrowedDown(t *testing.T) {
	points := append(flat(37, point{4, 10, 1000}), flat(28, point{5, 10, 1000})...)
	f := newFakeCommits(points...)
	h := f.history(t, Interval{Commits: 32})

	assert.Equal(t, []string{"c0", "c32", "c64"}, ids(h.Runs), "the extra commits are not in the table")
	assert.Equal(t, []string{"c37 average_complexity"}, found(h))
	assert.Len(t, f.analyzed, 3+5, "half of the gap at a time")
	assert.Contains(t, h.Notes, "only a sample of the commits was analyzed (every 32 commits); regressions that a later commit offset can be missing")
}

func TestCommitHistory_RegressionsAreOldestFirst(t *testing.T) {
	h := newFakeCommits(point{4, 10, 1000}, point{4, 20, 1000}, point{4, 20, 1000}, point{5, 20, 1000}, point{5, 20, 1000}).history(t, Interval{Commits: 4})
	assert.Equal(t, []string{"c1 issues_per_1000_lines", "c3 average_complexity"}, found(h))
}

func TestCommitHistory_GradualChangeNamesNoCommit(t *testing.T) {
	var points []point
	for i := 0; i <= 8; i++ {
		points = append(points, point{4 + 0.04*float64(i), 10, 1000}) // 1% at a time
	}
	h := newFakeCommits(points...).history(t, Interval{Commits: 8})
	assert.Empty(t, h.Regressions)
	assert.Contains(t, h.Notes, "average complexity got 8.0% worse from c0 to c8, but the search between them found no single commit behind it; run without --every to see each one")
}

func TestCommitHistory_NarrowingSkipsCommitsWithoutFiles(t *testing.T) {
	h := newFakeCommits(point{4, 10, 1000}, point{}, point{}, point{}, point{5, 10, 1000}).history(t, Interval{Commits: 4})
	assert.Equal(t, []string{"c4 average_complexity"}, found(h))
}

func TestCommitHistory_FewCommits(t *testing.T) {
	h := newFakeCommits(point{4, 10, 1000}).history(t, Interval{})
	assert.Equal(t, []string{"only 1 commit was analyzed; a trend needs at least 2"}, h.Notes)

	h = newFakeCommits(point{}, point{4, 10, 1000}, point{4, 10, 1000}).history(t, Interval{})
	assert.Equal(t, []string{"1 commit has no source files to analyze"}, h.Notes)
}

func TestCommitHistory_AnalysisError(t *testing.T) {
	_, err := NewComparator(5).CommitHistory("/p", newFakeCommits(point{}).commits, Interval{}, func([]git.Commit) ([]Run, error) {
		return nil, errors.New("boom")
	})
	assert.EqualError(t, err, "boom")
}

func TestHistory_CommitFieldsOnlyForCommits(t *testing.T) {
	data, err := json.Marshal(NewComparator(5).NewHistory("/p", []Run{{ID: "a"}}))
	require.NoError(t, err)
	for _, field := range []string{"source", "regressions", "author", "subject", "changes"} {
		assert.NotContains(t, string(data), `"`+field+`"`)
	}
	data, err = json.Marshal(newFakeCommits(point{4, 10, 1000}).history(t, Interval{}))
	require.NoError(t, err)
	assert.Contains(t, string(data), `"regressions":[]`)
}

func TestInterval(t *testing.T) {
	f := newFakeCommits(flat(20, point{4, 10, 1000})...) // c19 is the newest, one a day
	for text, want := range map[string][]string{
		"1":  ids(f.history(t, Interval{}).Runs),
		"8":  {"c3", "c11", "c19"},
		"50": {"c19"},
		"1w": {"c5", "c12", "c19"},
		"5d": {"c4", "c9", "c14", "c19"},
	} {
		every, err := ParseInterval(text)
		require.NoError(t, err, text)
		assert.Equal(t, want, ids(f.history(t, every).Runs), text)
	}
	for _, text := range []string{"", "0", "-1", "0d", "w", "2m", "1.5w", "1 w", "99999999999d"} {
		_, err := ParseInterval(text)
		assert.ErrorContains(t, err, "such as 10, 7d or 4w", text)
	}
}

// A rebase can leave a commit that is newer than its child.
func TestInterval_DatesOutOfOrder(t *testing.T) {
	f := newFakeCommits(flat(10, point{4, 10, 1000})...)
	f.commits[3].Time = f.commits[0].Time.AddDate(1, 0, 0)
	assert.Equal(t, []string{"c2", "c9"}, ids(f.history(t, Interval{Period: 7 * 24 * time.Hour}).Runs))
}
