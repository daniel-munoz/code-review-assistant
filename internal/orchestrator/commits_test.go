package orchestrator

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// commitAll writes files into the repository and commits everything. It removes
// the files in remove first.
func commitAll(t *testing.T, dir, message string, files map[string]string, remove ...string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	for _, name := range remove {
		require.NoError(t, os.RemoveAll(filepath.Join(dir, name)))
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {
		"-c", "user.name=Ann", "-c", "user.email=ann@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", message,
	}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
}

// analyzeAll analyzes every commit, newest first. A missing total is -1.
func analyzeAll(t *testing.T, cfg *config.Config, target string) (lines []int, a *CommitAnalyzer) {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	commits, err := git.MainLine(target, 0)
	require.NoError(t, err)
	a, err = NewCommitAnalyzer(cfg, target)
	require.NoError(t, err)
	runs, err := a.Analyze(context.Background(), commits)
	require.NoError(t, err)
	require.Len(t, runs, len(commits))
	for i, run := range runs {
		assert.Equal(t, commits[i].Hash, run.GitCommit)
		assert.Equal(t, commits[i].Subject, run.Subject)
		assert.Nil(t, run.Metrics.Coverage)
		if run.Metrics.TotalLines == nil {
			lines = append(lines, -1)
		} else {
			lines = append(lines, int(*run.Metrics.TotalLines))
		}
	}
	require.NoError(t, a.Close())
	left, err := os.ReadDir(os.TempDir())
	require.NoError(t, err)
	assert.Empty(t, left, "nothing is left in the temporary directory")
	return lines, a
}

func TestCommitAnalyzer(t *testing.T) {
	dir := t.TempDir()
	commitAll(t, dir, "docs", map[string]string{"README.md": "hi\n"})
	commitAll(t, dir, "python first", map[string]string{"setup.py": "x = 1\n", "app/a.py": "x = 1\n"})
	commitAll(t, dir, "add go", map[string]string{"go.mod": "module m\n", "app/a.go": "package a\n\nfunc F() {}\n"})
	commitAll(t, dir, "rename", map[string]string{"app/b.go": "package a\n\nfunc F() {}\n"}, "app/a.go")
	commitAll(t, dir, "broken", map[string]string{"app/c.go": "not go\n"})
	require.NoError(t, os.WriteFile(filepath.Join(dir, "app", "uncommitted.go"), []byte("package a\n"), 0o644))

	cfg := config.Default()
	cfg.Storage.Enabled, cfg.Comparison.Enabled = true, true // Neither may be used
	cfg.Storage.Path = filepath.Join(dir, "history")
	lines, a := analyzeAll(t, cfg, dir)
	assert.Equal(t, []int{4, 4, 4, -1, -1}, lines, "the language is the one of today")
	assert.Equal(t, 1, a.Unparsed())
	assert.NoDirExists(t, cfg.Storage.Path)

	cfg.Language = "go"
	lines, _ = analyzeAll(t, cfg, filepath.Join(dir, "app"))
	assert.Equal(t, []int{4, 4, 4, -1, -1}, lines, "a directory of the repository")
}

func TestCommitAnalyzer_Projects(t *testing.T) {
	dir := t.TempDir()
	commitAll(t, dir, "one", map[string]string{"api/go.mod": "module api\n", "api/a.go": "package a\n"})
	commitAll(t, dir, "two", map[string]string{"web/go.mod": "module web\n", "web/w.go": "package w\n\n// W\n", "lib/l.go": "package l\n"})

	all := config.Default()
	all.Project = config.AllProjects
	lines, _ := analyzeAll(t, all, dir)
	assert.Equal(t, []int{6, 2}, lines, "detected in each commit")

	one := config.Default()
	one.Project = "web"
	lines, _ = analyzeAll(t, one, dir)
	assert.Equal(t, []int{4, -1}, lines)

	listed := config.Default()
	listed.Project = config.AllProjects
	listed.Projects = []config.ProjectConfig{{Name: "api", Path: "api", Shared: []string{"lib"}}, {Name: "web", Path: "web"}}
	lines, _ = analyzeAll(t, listed, dir)
	assert.Equal(t, []int{8, 2}, lines, "directories that a commit lacks are left out")
}

func TestCommitAnalyzer_StopsWhenCanceled(t *testing.T) {
	dir := t.TempDir()
	commitAll(t, dir, "one", map[string]string{"go.mod": "module m\n", "a.go": "package a\n"})
	commits, err := git.MainLine(dir, 0)
	require.NoError(t, err)
	a, err := NewCommitAnalyzer(config.Default(), dir)
	require.NoError(t, err)
	defer a.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = a.Analyze(ctx, commits)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestNewCommitAnalyzer_ReportsConfigErrors(t *testing.T) {
	_, err := NewCommitAnalyzer(config.Default(), t.TempDir())
	assert.ErrorContains(t, err, "failed to detect language")
}
