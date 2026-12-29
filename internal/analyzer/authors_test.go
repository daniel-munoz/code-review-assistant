package analyzer

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func by(name string, daysAgo int, files map[string]git.FileChanges) git.CommitChanges {
	return git.CommitChanges{Signature: git.Signature{Name: name, Email: name + "@home", Time: day(28).AddDate(0, 0, -daysAgo)}, Files: files}
}

// authorFixture has a.go and b.go with the lines of blameFixture: 3 by Ana, 3 by
// Luis, 2 that aren't committed, and 2 older than the clone.
func authorFixture(t *testing.T) (*AnalysisResult, *fakeBlame, *AuthorSource) {
	t.Helper()
	blame, dir := blameFixture(t)
	for _, commit := range blame.lines {
		if commit.Hash != "" {
			commit.Email = commit.Author + "@home"
		}
	}
	function := func(start, end, complexity int) *parser.FunctionMetrics {
		return &parser.FunctionMetrics{StartLine: start, EndLine: end, Complexity: complexity}
	}
	result := &AnalysisResult{Files: []*FileAnalysis{
		{Path: filepath.Join(dir, "a.go"), Metrics: &parser.FileMetrics{Functions: []*parser.FunctionMetrics{function(1, 4, 3), function(4, 5, 7), function(6, 7, 50), function(7, 9, 50)}}},
		{Path: filepath.Join(dir, "b.go"), Metrics: &parser.FileMetrics{Functions: []*parser.FunctionMetrics{function(1, 2, 6)}}},
	}}
	history := &git.History{ByCommit: []git.CommitChanges{
		by("Luis", 5, map[string]git.FileChanges{"a.go": {Commits: 1, Added: 4, Removed: 1}, "README.md": {Commits: 1, Added: 500}}),
		by("Eva", 6, map[string]git.FileChanges{"README.md": {Commits: 1, Added: 9}}),
		by("Ana", 50, map[string]git.FileChanges{"a.go": {Commits: 1, Added: 1}, "b.go": {Commits: 1, Added: 2}}),
		by("Ana", 400, map[string]git.FileChanges{"a.go": {Commits: 1, Added: 10}}),
	}}
	var signatures []git.Signature
	for _, commit := range history.ByCommit {
		signatures = append(signatures, commit.Signature)
	}
	return result, blame, &AuthorSource{Root: dir, History: history, People: git.NewPeople(signatures, false), Blamer: blame, Now: day(28)}
}

func TestAddAuthors(t *testing.T) {
	result, _, source := authorFixture(t)
	require.Empty(t, AddAuthors(result, source, 2, nil))

	report := result.Authors
	require.Len(t, report.Authors, 2, "Eva only changed a file that is not in the report")
	assert.Equal(t, &AuthorStats{
		Author:        "Ana",
		AuthorChanges: AuthorChanges{Commits: 2, LinesAdded: 13, FilesTouched: 2},
		LinesOwned:    6, OwnershipPercent: 30, Functions: 2, AverageComplexity: 4.5,
		Periods: map[int]AuthorChanges{30: {}, 90: {Commits: 1, LinesAdded: 3, FilesTouched: 2}, 365: {Commits: 1, LinesAdded: 3, FilesTouched: 2}},
	}, report.Authors[0], "most commits first")
	luis := AuthorChanges{Commits: 1, LinesAdded: 4, LinesRemoved: 1, FilesTouched: 1}
	assert.Equal(t, &AuthorStats{
		Author: "Luis", AuthorChanges: luis,
		LinesOwned: 6, OwnershipPercent: 30, Functions: 1, AverageComplexity: 7,
		Periods: map[int]AuthorChanges{30: luis, 90: luis, 365: luis},
	}, report.Authors[1])
	assert.Equal(t, map[int]int{30: 1, 90: 2, 365: 2}, report.Active)
	assert.Equal(t, 4, report.UncommittedLines)
	assert.Equal(t, 4, report.UnknownLines)
	assert.Equal(t, []*FileOwner{{Author: "Ana", Lines: 3, Percent: 30}, {Author: "Luis", Lines: 3, Percent: 30}}, result.Files[0].Owners)
}

func TestAddAuthors_JSON(t *testing.T) {
	result, _, source := authorFixture(t)
	data, err := json.Marshal(result)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "owners")
	assert.NotContains(t, string(data), `"authors"`)

	AddAuthors(result, source, 1, nil)
	data, err = json.Marshal(result)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"active":{"30":1,"365":2,"90":2}`)
	assert.Contains(t, string(data), `"owners":[{"author":"Ana","lines":3,"percent":30}`)
	assert.NotContains(t, string(data), "@home")
}

// A file that can't be blamed still counts for the commits.
func TestAddAuthors_WithoutTheBlameOfAFile(t *testing.T) {
	result, blame, source := authorFixture(t)
	blame.err["b.go"] = errors.New("no")
	errs := AddAuthors(result, source, 1, nil)
	require.Len(t, errs, 1)
	assert.ErrorContains(t, errs[0], "b.go")
	assert.Nil(t, result.Files[1].Owners)
	assert.Equal(t, 2, result.Authors.Authors[0].Commits)
	assert.Equal(t, 3, result.Authors.Authors[0].LinesOwned)
}

func TestAddAuthors_Anonymous(t *testing.T) {
	result, _, source := authorFixture(t)
	source.People = git.NewPeople([]git.Signature{{Name: "Luis", Email: "Luis@home", Time: day(5)}, {Name: "Ana", Email: "Ana@home", Time: day(1)}}, true)
	AddAuthors(result, source, 1, nil)
	data, err := json.Marshal(result)
	require.NoError(t, err)
	assert.Contains(t, string(data), "Author 1")
	assert.NotContains(t, string(data), "Ana")
	assert.NotContains(t, string(data), "Luis")
}

// One person is one author, whichever name a commit has.
func TestAddBlame_NamesPeople(t *testing.T) {
	issues := func(dir string) *AnalysisResult {
		return &AnalysisResult{Issues: []*Issue{{File: filepath.Join(dir, "a.go"), Line: 1}, {File: filepath.Join(dir, "a.go"), Line: 4}, {File: filepath.Join(dir, "a.go"), Line: 6}}}
	}
	signatures := []git.Signature{{Name: "Ana Núñez", Email: "ana@home", Time: time.Unix(1, 0)}}
	blame, dir := blameFixture(t)
	for _, commit := range blame.lines {
		if commit.Hash != "" {
			commit.Email = "ana@home"
		}
	}
	result := issues(dir)
	require.Empty(t, AddBlame(result, blame, git.NewPeople(signatures, false), 1, nil))
	assert.Equal(t, []*AuthorIssues{{Author: "Ana Núñez", Issues: 2}}, result.Blame.Authors)
	assert.Equal(t, "aaa", result.Issues[0].Blame.Introduced.Commit)

	blame.calls = map[string][]git.LineRange{}
	result = issues(dir)
	require.Empty(t, AddBlame(result, blame, git.NewPeople(signatures, true), 1, nil))
	assert.Equal(t, &LineChange{Author: "Author 1", Date: day(1)}, result.Issues[0].Blame.Introduced, "the hash leads to the name")
	assert.Equal(t, &LineChange{Uncommitted: true}, result.Issues[2].Blame.Introduced)
}
