package orchestrator

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// copied is a Go function whose name can be chosen, and 9 lines long.
func copied(name string) string {
	return "\nfunc " + name + `(a string, b string) string {
	first := strings.TrimSpace(a)
	second := strings.TrimSpace(b)
	if first == "" || second == "" {
		return strings.Repeat(first, 2)
	}
	third := strings.Join([]string{first, second}, ",")
	return strings.ToUpper(third)
}
`
}

func copyIn(pkg, name string) string {
	return "package " + pkg + "\n\nimport \"strings\"\n" + copied(name)
}

// duplicatePlaces describes the groups of a result: "a.go:5 b.go:5".
func duplicatePlaces(t *testing.T, dir string, r *analyzer.AnalysisResult) []string {
	t.Helper()
	require.NotNil(t, r.Duplicates)
	groups := []string{}
	for _, group := range r.Duplicates.Groups {
		var places []string
		for _, p := range group.Places {
			places = append(places, relPlace(t, dir, p.File, p.Line))
		}
		groups = append(groups, strings.Join(places, " "))
	}
	return groups
}

func relPlace(t *testing.T, dir, file string, line int) string {
	t.Helper()
	rel, err := filepath.Rel(dir, file)
	require.NoError(t, err)
	return filepath.ToSlash(rel) + ":" + strconv.Itoa(line)
}

func duplicateIssues(r *analyzer.AnalysisResult) []*analyzer.Issue {
	var issues []*analyzer.Issue
	for _, issue := range r.Issues {
		if issue.Type == constants.DuplicateCode {
			issues = append(issues, issue)
		}
	}
	return issues
}

func withoutCoverage(cfg *config.Config) { cfg.Analysis.EnableCoverage = false }

func TestDuplicates_FullRun(t *testing.T) {
	dir := newGoRepo(t)
	writeFiles(t, dir, map[string]string{"x/one.go": copyIn("x", "One"), "y/two.go": copyIn("y", "Two"), "y/two_test.go": copyIn("y", "Three")})

	r := runDiffJSON(t, dir, config.DiffConfig{}, withoutCoverage).result
	assert.Equal(t, []string{"x/one.go:5 y/two.go:5"}, duplicatePlaces(t, dir, r), "test files are excluded")
	assert.Equal(t, analyzer.SimilarDuplicate, r.Duplicates.Groups[0].Kind)
	assert.Equal(t, 18, r.Duplicates.DuplicatedLines)
	assert.Equal(t, r.TotalCodeLines, r.Duplicates.CodeLines)

	issues := duplicateIssues(r)
	require.Len(t, issues, 1)
	assert.Equal(t, "info", issues[0].Severity)
	assert.Equal(t, "Similar code is in y/two.go:5-13", issues[0].Message)
	assert.Equal(t, "One", issues[0].Function)
	assert.Equal(t, []analyzer.Place{{File: filepath.Join(dir, "y", "two.go"), Line: 5, EndLine: 13, Function: "Two"}}, issues[0].Related)
}

func TestDuplicates_Off(t *testing.T) {
	dir := newGoRepo(t)
	writeFiles(t, dir, map[string]string{"x/one.go": copyIn("x", "One"), "y/two.go": copyIn("y", "Two")})
	gitT(t, dir, "add", ".")
	for name, tt := range map[string]struct {
		diff   config.DiffConfig
		change func(*config.Config)
	}{
		"setting": {change: func(c *config.Config) { c.Analysis.EnableDuplicates = false }},
		"quick":   {change: func(c *config.Config) { c.Analysis.Quick = true }},
		"diff":    {diff: config.DiffConfig{Mode: "staged"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := runDiffJSON(t, dir, tt.diff, func(c *config.Config) {
				withoutCoverage(c)
				if tt.change != nil {
					tt.change(c)
				}
			}).result
			assert.Nil(t, r.Duplicates)
			assert.Empty(t, duplicateIssues(r))
		})
	}
}

func TestDuplicates_DiffComparesWithTheWholeProject(t *testing.T) {
	dir := newGoRepo(t)
	writeFiles(t, dir, map[string]string{
		"x/one.go": copyIn("x", "One"), "y/both.go": copyIn("y", "Old") + "\nvar gap int\n",
	})
	gitT(t, dir, "add", ".")
	gitT(t, dir, "commit", "-qm", "copies")
	writeFiles(t, dir, map[string]string{"z/new.go": copyIn("z", "New"), "z/plain.go": "package z\n"})
	gitT(t, dir, "add", ".")
	// Only the index counts with --staged
	writeFiles(t, dir, map[string]string{"z/new.go": "package z\n", "z/untracked.go": copyIn("z", "Untracked")})

	diff := config.DiffConfig{Mode: "staged", WithDuplicates: true}
	r := runDiffJSON(t, dir, diff, func(c *config.Config) { c.Analysis.EnableDuplicates = false }).result
	assert.Equal(t, []string{"x/one.go:5 y/both.go:5 z/new.go:5"}, duplicatePlaces(t, dir, r))
	assert.Equal(t, []int{9, 12}, []int{r.Duplicates.DuplicatedLines, r.Duplicates.CodeLines}, "of the changed files")
	issues := duplicateIssues(r)
	require.Len(t, issues, 1)
	assert.Equal(t, filepath.Join(dir, "z", "new.go"), issues[0].File, "at the place in the change")
	assert.Equal(t, "Similar code is in x/one.go:5-13 and y/both.go:5-13", issues[0].Message)
	assert.Equal(t, "One", issues[0].Related[0].Function, "of a file that didn't change")

	gitT(t, dir, "reset", "-q", "--hard")
	touch(t, dir, "a/a.go")
	r = runDiffJSON(t, dir, config.DiffConfig{Mode: "since", Ref: "HEAD", WithDuplicates: true}, nil).result
	assert.Empty(t, duplicatePlaces(t, dir, r), "the change has no part in it")
	assert.Zero(t, r.Duplicates.DuplicatedLines)
}

func TestDuplicates_ChangedLines(t *testing.T) {
	dir := newGoRepo(t)
	two := copyIn("y", "Two") + copied("Again") + "\nvar gap int\n"
	writeFiles(t, dir, map[string]string{"x/one.go": copyIn("x", "One"), "y/two.go": two})
	gitT(t, dir, "add", ".")
	gitT(t, dir, "commit", "-qm", "copies")
	diff := config.DiffConfig{Mode: "since", Ref: "HEAD", ChangedLines: true, WithDuplicates: true}
	onlyDuplicates := func(c *config.Config) { c.Analysis.DetectMagicNumbers = false }

	writeFiles(t, dir, map[string]string{"y/two.go": strings.Replace(two, "gap int", "gap bool", 1)})
	r := runDiffJSON(t, dir, diff, onlyDuplicates).result
	assert.Empty(t, duplicateIssues(r))
	assert.Empty(t, r.Duplicates.Groups)
	assert.Equal(t, 18, r.Duplicates.DuplicatedLines, "still those of the whole file")
	assert.Equal(t, []int{0, 1}, []int{r.Scope.Lines.Issues, r.Scope.Lines.TotalIssues})

	at := strings.LastIndex(two, "strings.Repeat(first, 2)")
	writeFiles(t, dir, map[string]string{"y/two.go": two[:at] + "strings.Repeat(first, 3)" + two[at+len("strings.Repeat(first, 3)"):]})
	r = runDiffJSON(t, dir, diff, onlyDuplicates).result
	issues := duplicateIssues(r)
	require.Len(t, issues, 1)
	assert.Equal(t, 15, issues[0].Line, "at the copy that changed, not the first in the file")
	assert.Len(t, issues[0].Related, 2)
	assert.Equal(t, 1, r.Scope.Lines.Issues)
}

func TestDuplicates_Projects(t *testing.T) {
	dir := newMonorepo(t)
	writeFiles(t, dir, map[string]string{
		"services/api/copy.go":     copyIn("main", "One"),
		"services/billing/copy.go": copyIn("main", "Two"),
		"common/copy.go":           copyIn("common", "Three"),
	})
	r := runDiffJSON(t, dir, config.DiffConfig{}, project("all", withProjects(
		config.ProjectConfig{Name: "api", Path: "services/api", Shared: []string{"common"}},
		config.ProjectConfig{Name: "billing", Path: "services/billing", Shared: []string{"common"}},
		config.ProjectConfig{Name: "worker", Path: "services/worker"},
	))).result
	assert.Equal(t, []string{"common/copy.go:5 services/api/copy.go:5 services/billing/copy.go:5"}, duplicatePlaces(t, dir, r))
	places := r.Duplicates.Groups[0].Places
	assert.Equal(t, [][]string{{"api", "billing"}, {"api"}, {"billing"}}, [][]string{places[0].Projects, places[1].Projects, places[2].Projects})
	assert.Equal(t, 27, r.Duplicates.DuplicatedLines, "the shared file counts once")
	assert.Equal(t, [][]string{{"api", "billing"}}, issuesOfType(r, constants.DuplicateCode))
	for _, p := range r.Projects {
		count := 0
		for _, issue := range r.Issues {
			for _, name := range issue.Projects {
				if name == p.Name {
					count++
				}
			}
		}
		assert.Equal(t, count, p.IssueCount, p.Name)
	}
}

func TestDuplicates_LanguagesAreComparedWithThemselves(t *testing.T) {
	dir := newGoRepo(t)
	const python = `def one(a, b):
    first = strip(a)
    second = strip(b)
    if first == "" or second == "":
        return first
    third = join([first, second], ",", first, a, b)
    return upper(third, first, second, a, b)
`
	writeFiles(t, dir, map[string]string{
		"x/one.go": copyIn("x", "One"), "y/two.go": copyIn("y", "Two"),
		"one.py": python, "two.py": strings.Replace(python, "one", "two", 1), "same.js": "f()\n",
	})
	r := runDiffJSON(t, dir, config.DiffConfig{}, func(c *config.Config) {
		withoutCoverage(c)
		c.Language = AllLanguages
	}).result
	assert.Equal(t, []string{"x/one.go:5 y/two.go:5", "one.py:1 two.py:1"}, duplicatePlaces(t, dir, r))
	assert.Equal(t, r.TotalCodeLines, r.Duplicates.CodeLines)
	issues := duplicateIssues(r)
	assert.ElementsMatch(t, []string{"go", "python"}, []string{issues[0].Language, issues[1].Language})
	total := 0
	for _, l := range r.Languages {
		total += l.IssueCount
	}
	assert.Equal(t, len(r.Issues), total)
}

func TestDuplicates_Ignored(t *testing.T) {
	dir := newGoRepo(t)
	writeFiles(t, dir, map[string]string{
		"x/one.go": copyIn("x", "One"), "y/two.go": copyIn("y", "Two"),
		".cra-ignore": "ignore:\n  - type: duplicate_code\n    file: y/two.go\n    function: Two\n    code: func Two(a string, b string) string {\n",
	})
	r := runDiffJSON(t, dir, config.DiffConfig{}, withoutCoverage).result
	assert.Empty(t, r.Duplicates.Groups, "the entry names the second place")
	assert.Equal(t, 18, r.Duplicates.DuplicatedLines)
	assert.Empty(t, duplicateIssues(r))
	assert.Equal(t, 1, r.IgnoredIssues)
}

func TestDuplicates_WatchReadsOnlyChangedFiles(t *testing.T) {
	dir := newGoRepo(t)
	writeFiles(t, dir, map[string]string{"x/one.go": copyIn("x", "One"), "y/two.go": copyIn("y", "Two")})
	o := newWatched(t, dir)
	rerun(t, o, dir)
	require.Len(t, o.Result().Duplicates.Groups, 1)
	one, two := fileKey{"go", filepath.Join(dir, "x", "one.go")}, fileKey{"go", filepath.Join(dir, "y", "two.go")}
	before := map[fileKey]*readCode{one: o.reuse.code[one], two: o.reuse.code[two]}
	require.NotNil(t, before[one])

	writeFiles(t, dir, map[string]string{"y/two.go": copyIn("y", "Other") + copied("Two")})
	rerun(t, o, dir)
	assert.Same(t, before[one].code, o.reuse.code[one].code)
	assert.NotSame(t, before[two].code, o.reuse.code[two].code)
	assert.Len(t, o.Result().Duplicates.Groups[0].Places, 3)

	require.NoError(t, os.Remove(two.path))
	rerun(t, o, dir)
	assert.Empty(t, o.Result().Duplicates.Groups)
	assert.NotContains(t, o.reuse.code, two)
}
