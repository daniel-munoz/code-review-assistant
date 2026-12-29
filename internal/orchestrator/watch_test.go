package orchestrator

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newWatched creates an Orchestrator for repeated runs over dir. Reports go to
// a file outside it.
func newWatched(t *testing.T, dir string, changes ...func(*config.Config)) *Orchestrator {
	t.Helper()
	cfg := config.Default()
	cfg.Analysis.EnableCoverage = false
	cfg.Output.Format = "json"
	cfg.Output.OutputFile = filepath.Join(t.TempDir(), "report.json")
	for _, change := range changes {
		change(cfg)
	}
	o, err := NewForWatch(cfg, dir)
	require.NoError(t, err)
	o.stderr = io.Discard
	return o
}

func rerun(t *testing.T, o *Orchestrator, dir string) RunStats {
	t.Helper()
	stats, err := o.Rerun(dir)
	require.NoError(t, err)
	return stats
}

func newWatchedProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":    "module example.com/x\n\ngo 1.24\n",
		"a.go":      "package x\n\nfunc a" + manyParams,
		"b.go":      "package x\n\nfunc b" + manyParams,
		"sub/c.go":  "package sub\n\nfunc c() {}\n",
		"gen/g.go":  "package gen\n",
		"README.md": "# x\n",
	})
	return dir
}

func TestRerun_AnalyzesOnlyChangedFiles(t *testing.T) {
	dir := newWatchedProject(t)
	o := newWatched(t, dir)
	assert.Equal(t, RunStats{Files: 4, Analyzed: 4}, rerun(t, o, dir))
	first := o.Result()

	assert.Equal(t, RunStats{Files: 4, Analyzed: 0}, rerun(t, o, dir))
	assert.ElementsMatch(t, first.Issues, o.Result().Issues, "the report still covers every file")
	assert.Equal(t, first.TotalLines, o.Result().TotalLines)

	writeFiles(t, dir, map[string]string{"b.go": "package x\n\nfunc b() {}\n"})
	assert.Equal(t, RunStats{Files: 4, Analyzed: 1}, rerun(t, o, dir))
	assert.Len(t, issuesOfType(first, "too_many_parameters"), 2)
	assert.Len(t, issuesOfType(o.Result(), "too_many_parameters"), 1)
}

func TestRerun_ForgetsDeletedFiles(t *testing.T) {
	dir := newWatchedProject(t)
	o := newWatched(t, dir)
	rerun(t, o, dir)
	require.NoError(t, os.Remove(filepath.Join(dir, "b.go")))
	for i := range 5 { // Edits must not add up either
		appendFile(t, filepath.Join(dir, "a.go"), "\n// edit\n")
		assert.Equal(t, 1, rerun(t, o, dir).Analyzed, i)
	}
	assert.Equal(t, 3, o.Result().TotalFiles)
	assert.Len(t, o.reuse.files, 3)
	assert.Len(t, o.reuse.issues, 3)
}

func TestRerun_ReportsABrokenFileUntilItIsFixed(t *testing.T) {
	dir := newWatchedProject(t)
	o := newWatched(t, dir)
	writeFiles(t, dir, map[string]string{"b.go": "package x\n\nfunc {\n"})
	for range 2 {
		var stderr bytes.Buffer
		o.stderr = &stderr
		rerun(t, o, dir)
		assert.Contains(t, stderr.String(), "b.go")
		assert.Equal(t, 3, o.Result().TotalFiles)
	}
}

func TestRerun_KeepsProjectsApart(t *testing.T) {
	dir := newMonorepo(t)
	strict := config.ProjectConfig{Name: "billing", Path: "services/billing", Shared: []string{"common"}}
	other := config.ProjectConfig{Name: "api", Path: "services/api", Shared: []string{"common"}}
	o := newWatched(t, dir, project("all"), withProjects(strict, other))
	rerun(t, o, dir)
	first := o.Result()
	assert.Equal(t, 0, rerun(t, o, dir).Analyzed)
	assert.ElementsMatch(t, first.Issues, o.Result().Issues, "issues are not tagged twice")
	assert.Equal(t, filesByProject(t, dir, first), filesByProject(t, dir, o.Result()))
}

func TestWatchScope(t *testing.T) {
	dir := newWatchedProject(t)
	o := newWatched(t, dir, func(cfg *config.Config) {
		cfg.Analysis.ExcludePatterns = append(cfg.Analysis.ExcludePatterns, "gen/**")
	})
	scope := o.WatchScope(dir)
	assert.Equal(t, []string{dir}, scope.Dirs())

	at := func(name string) string { return filepath.Join(dir, filepath.FromSlash(name)) }
	for name, want := range map[string]bool{
		"a.go": true, "sub/c.go": true, "new.go": true, "go.mod": true,
		"README.md": false, "gen/g.go": false, "app.py": false, "gen/go.mod": false,
	} {
		assert.Equal(t, want, scope.HasFile(at(name)), name)
	}
	for name, want := range map[string]bool{
		"sub": true, "gen": false, ".git": false, "sub/.git": false, "web/node_modules": false, ".": true,
	} {
		assert.Equal(t, want, scope.HasDir(at(name)), name)
	}
}

func TestWatchScope_Projects(t *testing.T) {
	dir := newMonorepo(t)
	at := func(name string) string { return filepath.Join(dir, filepath.FromSlash(name)) }

	all := newWatched(t, dir, project("all")).WatchScope(dir)
	assert.ElementsMatch(t, []string{at("services/api"), at("services/billing"), at("services/worker"), at("web")}, all.Dirs())
	assert.True(t, all.HasFile(at("services/worker/app.py")))
	assert.False(t, all.HasFile(at("release.py")), "it is in no project")

	api := newWatched(t, dir, project("services/api")).WatchScope(dir)
	assert.Equal(t, []string{at("services/api")}, api.Dirs())
	assert.False(t, api.HasFile(at("services/billing/main.go")))
}

func TestWatchScope_RelativeTarget(t *testing.T) {
	dir := newWatchedProject(t)
	t.Chdir(dir)
	scope := newWatched(t, ".").WatchScope(".")
	assert.True(t, scope.HasFile("sub/c.go"))
	assert.True(t, scope.HasDir("."))
	assert.False(t, scope.HasDir(".git"))
}

func TestRerun_ReadsTheHistoryAgainAfterACommit(t *testing.T) {
	dir := newWatchedProject(t)
	commit := func(message string) {
		for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", message}} {
			gitT(t, dir, args...)
		}
	}
	commit("first")
	o := newWatched(t, dir)
	rerun(t, o, dir)
	history := o.history
	require.NotNil(t, history)
	rerun(t, o, dir)
	assert.Same(t, history, o.history)

	appendFile(t, filepath.Join(dir, "a.go"), "\n// edit\n")
	commit("second")
	rerun(t, o, dir)
	assert.Equal(t, 2, o.Result().Churn.Commits)
}

// The issues of an unchanged file are used again, but not their blame.
func TestRerun_ReadsBlameAgain(t *testing.T) {
	dir := newWatchedProject(t)
	gitT(t, dir, "init", "-q")
	o := newWatched(t, dir, func(cfg *config.Config) { cfg.Analysis.IncludeBlame = true })
	rerun(t, o, dir)
	assert.Equal(t, 2, o.Result().Blame.Uncommitted)

	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "first")
	assert.Zero(t, rerun(t, o, dir).Analyzed)
	assert.Zero(t, o.Result().Blame.Uncommitted)
	assert.Len(t, o.Result().Blame.Authors, 1)
}

func appendFile(t *testing.T, path, text string) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(data, text...), 0o644))
}

// Blame is slow, so a run only asks for the files that changed.
func TestRerun_RemembersOwnersUntilTheNextCommit(t *testing.T) {
	dir := newWatchedProject(t)
	gitT(t, dir, "init", "-q")
	commit := func(author string) {
		gitT(t, dir, "add", "-A")
		gitT(t, dir, "-c", "user.name="+author, "-c", "user.email="+author+"@example.com", "commit", "-q", "-m", "change")
	}
	commit("Ana")
	o := newWatched(t, dir, func(cfg *config.Config) { cfg.Analysis.IncludeAuthors = true })
	rerun(t, o, dir)
	require.NotNil(t, o.Result().Authors)
	assert.Equal(t, 4, o.authors.blamer.asked)
	assert.Zero(t, o.Result().Authors.UncommittedLines)

	appendFile(t, filepath.Join(dir, "a.go"), "// edit\n")
	rerun(t, o, dir)
	assert.Equal(t, 5, o.authors.blamer.asked)
	assert.Equal(t, 1, o.Result().Authors.UncommittedLines)
	assert.Equal(t, 1, o.Result().Authors.Authors[0].Commits)

	commit("Luis")
	rerun(t, o, dir)
	assert.Len(t, o.Result().Authors.Authors, 2)
	assert.Equal(t, 4, o.authors.blamer.asked, "a new commit can change every file")
}
