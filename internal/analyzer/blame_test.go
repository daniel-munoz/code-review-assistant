package analyzer

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func day(n int) time.Time { return time.Date(2026, 3, n, 12, 0, 0, 0, time.UTC) }

// fakeBlame has the same history for every file: ten lines, by commit.
type fakeBlame struct {
	mu    sync.Mutex
	lines []*git.BlameCommit
	calls map[string][]git.LineRange
	err   map[string]error
}

func (f *fakeBlame) Blame(path string, _ []byte, ranges []git.LineRange) ([]git.BlamedLines, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, again := f.calls[path]; again {
		return nil, errors.New("asked twice for " + path)
	}
	f.calls[path] = ranges
	var blamed []git.BlamedLines
	for i, commit := range f.lines {
		blamed = append(blamed, git.BlamedLines{LineRange: git.LineRange{Start: i + 1, End: i + 1}, Commit: commit})
	}
	return blamed, f.err[filepath.Base(path)]
}

func blameFixture(t *testing.T) (*fakeBlame, string) {
	t.Helper()
	ana := &git.BlameCommit{Hash: "aaa", Author: "Ana", Time: day(1)}
	luis := &git.BlameCommit{Hash: "bbb", Author: "Luis", Time: day(5)}
	old := &git.BlameCommit{Hash: "ccc", Author: "Eva", Time: day(2), CutOff: true}
	none := &git.BlameCommit{}
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.go"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n"), 0o644))
	}
	return &fakeBlame{
		//                          1    2    3    4     5     6     7    8    9    10
		lines: []*git.BlameCommit{ana, ana, ana, luis, luis, none, none, old, old, luis},
		calls: map[string][]git.LineRange{},
		err:   map[string]error{},
	}, dir
}

func TestAddBlame_FindsBothCommits(t *testing.T) {
	ana := &LineChange{Commit: "aaa", Author: "Ana", Date: day(1)}
	luis := &LineChange{Commit: "bbb", Author: "Luis", Date: day(5)}
	uncommitted := &LineChange{Uncommitted: true}
	for name, tc := range map[string]struct {
		issue Issue
		want  *IssueBlame
	}{
		"a line":                           {Issue{Line: 4}, &IssueBlame{Introduced: luis, LastChanged: luis}},
		"most lines and the latest":        {Issue{Line: 1, EndLine: 5}, &IssueBlame{Introduced: ana, LastChanged: luis}},
		"the older commit wins a tie":      {Issue{Line: 2, EndLine: 5}, &IssueBlame{Introduced: ana, LastChanged: luis}},
		"an edit that is not committed":    {Issue{Line: 1, EndLine: 6}, &IssueBlame{Introduced: ana, LastChanged: uncommitted}},
		"new code":                         {Issue{Line: 6, EndLine: 7}, &IssueBlame{Introduced: uncommitted, LastChanged: uncommitted}},
		"a whole file":                     {Issue{}, &IssueBlame{Introduced: ana, LastChanged: uncommitted}},
		"parameters are on the first line": {Issue{Type: "too_many_parameters", Line: 3, EndLine: 5}, &IssueBlame{Introduced: ana, LastChanged: ana}},
		"older than a shallow clone":       {Issue{Line: 8, EndLine: 9}, nil},
		"partly older":                     {Issue{Line: 8, EndLine: 10}, &IssueBlame{LastChanged: luis}},
		"a line past the end":              {Issue{Line: 10, EndLine: 12}, &IssueBlame{Introduced: luis, LastChanged: luis}},
		"no such line":                     {Issue{Line: 11}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			blame, dir := blameFixture(t)
			issue := tc.issue
			issue.File = filepath.Join(dir, "a.go")
			result := &AnalysisResult{Issues: []*Issue{&issue}}
			require.Empty(t, AddBlame(result, blame, nil, 1, nil))
			assert.Equal(t, tc.want, issue.Blame)
			for _, r := range blame.calls[issue.File] {
				assert.LessOrEqual(t, r.End, 10, "git refuses lines that the file doesn't have")
			}
		})
	}
}

func TestAddBlame_AsksOncePerFile(t *testing.T) {
	blame, dir := blameFixture(t)
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	result := &AnalysisResult{Issues: []*Issue{
		{File: a, Line: 1}, {File: a, Line: 4, EndLine: 5}, {File: b, Line: 2}, {File: b}, {Type: "low_coverage"},
	}}
	files := 0
	require.Empty(t, AddBlame(result, blame, nil, 4, func(done, total int) {
		files++
		assert.Equal(t, []int{files, 2}, []int{done, total})
	}))
	assert.Equal(t, 2, files)
	assert.ElementsMatch(t, []git.LineRange{{Start: 1, End: 1}, {Start: 4, End: 5}}, blame.calls[a])
	assert.Len(t, blame.calls, 2)
	assert.Nil(t, result.Issues[4].Blame, "an issue without a file")
}

func TestAddBlame_KeepsGoingAfterAnError(t *testing.T) {
	blame, dir := blameFixture(t)
	blame.err["a.go"] = errors.New("broken object")
	stale := &IssueBlame{LastChanged: &LineChange{Commit: "old"}}
	result := &AnalysisResult{Issues: []*Issue{
		{File: filepath.Join(dir, "a.go"), Line: 1, Blame: stale}, {File: filepath.Join(dir, "b.go"), Line: 1}, {File: filepath.Join(dir, "gone.go"), Line: 1},
	}}
	errs := AddBlame(result, blame, nil, 2, nil)
	require.Len(t, errs, 2)
	err := errors.Join(errs...)
	assert.ErrorContains(t, err, "broken object")
	assert.ErrorContains(t, err, "gone.go")
	assert.Nil(t, result.Issues[0].Blame)
	assert.Equal(t, "Ana", result.Issues[1].Blame.Introduced.Author)
	assert.Equal(t, 2, result.Blame.Unknown)
}

func blamedBy(author, severity string) *Issue {
	return &Issue{File: "a.go", Severity: severity, Language: "go", Blame: &IssueBlame{Introduced: &LineChange{Commit: "x", Author: author}}}
}

func TestBlameReport_GroupsByAuthor(t *testing.T) {
	issues := []*Issue{
		blamedBy("Luis", "info"), blamedBy("Ana", "error"), blamedBy("Eva", "warning"), blamedBy("Ana", "warning"),
		{File: "a.go", Blame: &IssueBlame{Introduced: &LineChange{Uncommitted: true}}},
		{File: "a.go", Blame: &IssueBlame{LastChanged: &LineChange{Commit: "x"}}},
		{File: "a.go"},
		{Type: "low_coverage"},
	}
	report := newBlameReport(issues)
	assert.Equal(t, &BlameReport{
		Authors: []*AuthorIssues{
			{Author: "Ana", Issues: 2, Errors: 1, Warnings: 1},
			{Author: "Eva", Issues: 1, Warnings: 1},
			{Author: "Luis", Issues: 1, Info: 1},
		},
		Uncommitted: 1,
		Unknown:     2,
	}, report)

	assert.Nil(t, (*BlameReport)(nil).over(issues))
	issues[0].Language = "python"
	result := &AnalysisResult{Issues: issues, Blame: report, Languages: []*LanguageSummary{{Language: "python"}}}
	assert.Equal(t, []*AuthorIssues{{Author: "Luis", Issues: 1, Info: 1}}, result.ForLanguage("python").Blame.Authors)
}

func TestIssueBlame_JSON(t *testing.T) {
	data, err := json.Marshal(IssueBlame{
		Introduced:  &LineChange{Commit: "aaa", Author: "Ana", Date: day(1)},
		LastChanged: &LineChange{Uncommitted: true},
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"introduced":{"commit":"aaa","author":"Ana","date":"2026-03-01T12:00:00Z"},"last_changed":{"uncommitted":true}}`, string(data))
	data, err = json.Marshal(Issue{})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "blame")
}
