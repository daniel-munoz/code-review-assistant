package cmd

import (
	"bytes"
	"errors"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/orchestrator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func issue(severity, file, function string, line int) *analyzer.Issue {
	return &analyzer.Issue{Type: "long_function", Severity: severity, File: file, Function: function, Line: line}
}

func TestCompareIssues(t *testing.T) {
	before := []*analyzer.Issue{issue("warning", "a.go", "f", 10), issue("warning", "a.go", "g", 40), issue("warning", "a.go", "g", 60)}
	now := []*analyzer.Issue{issue("warning", "a.go", "f", 25), issue("warning", "a.go", "g", 75), issue("error", "b.go", "h", 1)}

	added, fixed := compareIssues(before, now, nil)
	assert.Equal(t, []*analyzer.Issue{now[2]}, added, "an issue that only moved to another line is not new")
	assert.Equal(t, 1, fixed)
}

// scriptedSession runs a watchSession over results in place of an analysis.
type scriptedSession struct {
	*watchSession
	status        bytes.Buffer
	notifications []string
	cleared       int
}

func newScripted(failOn string, results ...any) *scriptedSession {
	s := &scriptedSession{}
	s.watchSession = &watchSession{
		status: &s.status,
		failOn: failOn,
		clear:  func() { s.cleared++ },
		notify: func(text string) { s.notifications = append(s.notifications, text) },
		analyze: func() (*analyzer.AnalysisResult, orchestrator.RunStats, error) {
			next := results[0]
			results = results[1:]
			if err, failed := next.(error); failed {
				return nil, orchestrator.RunStats{}, err
			}
			issues := next.([]*analyzer.Issue)
			return &analyzer.AnalysisResult{Issues: issues}, orchestrator.RunStats{Files: 40, Analyzed: 2}, nil
		},
	}
	return s
}

func TestWatchSession_SaysWhatChanged(t *testing.T) {
	f, g := issue("warning", "a.go", "f", 1), issue("warning", "a.go", "g", 9)
	s := newScripted("", []*analyzer.Issue{f}, []*analyzer.Issue{g}, []*analyzer.Issue{g})

	require.NoError(t, s.run(nil))
	assert.Contains(t, s.status.String(), "1 issue. Analyzed 2 of 40 files")
	assert.NotContains(t, s.status.String(), "new")
	assert.NotContains(t, s.status.String(), "Changed:")

	s.status.Reset()
	require.NoError(t, s.run([]string{"a.go", "b.go", "c.go", "d.go", "e.go"}))
	assert.Contains(t, s.status.String(), "Changed: a.go, b.go, c.go and 2 more\n")
	assert.Contains(t, s.status.String(), "1 issue (1 new, 1 fixed)")
	assert.Equal(t, 2, s.cleared)

	s.status.Reset()
	require.NoError(t, s.run([]string{"a.go"}))
	assert.Contains(t, s.status.String(), "1 issue (no change)")
}

func TestWatchSession_NotifiesOfNewIssuesAtTheThreshold(t *testing.T) {
	old, info, warning := issue("warning", "a.go", "f", 1), issue("info", "a.go", "g", 1), issue("warning", "a.go", "h", 1)
	for failOn, want := range map[string][]string{
		"":        {"1 new issue at or above warning"},
		"none":    {"1 new issue at or above warning"},
		"warning": {"1 new issue at or above warning"},
		"error":   nil,
	} {
		s := newScripted(failOn, []*analyzer.Issue{old}, []*analyzer.Issue{old, info}, []*analyzer.Issue{old, info, warning}, []*analyzer.Issue{old})
		for range 4 {
			require.NoError(t, s.run(nil))
		}
		assert.Equal(t, want, s.notifications, failOn)
	}
}

func TestWatchSession_FailOnIsShownNotReturned(t *testing.T) {
	s := newScripted("warning", []*analyzer.Issue{issue("warning", "a.go", "f", 1)})
	require.NoError(t, s.run(nil))
	assert.Contains(t, s.status.String(), "found 1 issue(s) at or above --fail-on=warning")
}

func TestWatchSession_GoesOnAfterAFailure(t *testing.T) {
	f := issue("warning", "a.go", "f", 1)
	s := newScripted("", []*analyzer.Issue{f}, errors.New("no Go files found"), []*analyzer.Issue{f})
	require.NoError(t, s.run(nil))
	assert.ErrorContains(t, s.run(nil), "no Go files")
	s.status.Reset()
	require.NoError(t, s.run(nil))
	assert.Contains(t, s.status.String(), "(no change)", "compared with the last run that worked")
}

func TestCompareIssues_MessagesWithNumbers(t *testing.T) {
	hotspot := func(message string) *analyzer.Issue {
		return &analyzer.Issue{Type: "hotspot", Severity: "info", File: "a.go", Message: message}
	}
	added, fixed := compareIssues([]*analyzer.Issue{hotspot("total complexity of 40")}, []*analyzer.Issue{hotspot("total complexity of 41")}, nil)
	assert.Empty(t, added, "the same issue with another number is not new")
	assert.Zero(t, fixed)

	// Issues about a package have only the message to tell them apart
	low := func(pkg string) *analyzer.Issue {
		return &analyzer.Issue{Type: "low_coverage", Severity: "warning", Message: "Package " + pkg + " has low test coverage"}
	}
	added, fixed = compareIssues([]*analyzer.Issue{low("a")}, []*analyzer.Issue{low("b")}, nil)
	assert.Len(t, added, 1)
	assert.Equal(t, 1, fixed)
}
