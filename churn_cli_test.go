package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// churnRepo returns a repository whose util.go changed in each of the given
// number of commits after the first.
func churnRepo(t *testing.T, commits int) string {
	t.Helper()
	dir := fixtureRepo(t)
	for i := range commits {
		body := "package sample\n\n" + strings.Repeat(fmt.Sprintf("// version %d\n", i), 40)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "util.go"), []byte(body), 0o644))
		gitCLI(t, dir, "commit", "-q", "-am", "change")
	}
	return dir
}

type churnReport struct {
	Result struct {
		Files []struct {
			Path  string `json:"path"`
			Churn *struct {
				Commits int     `json:"commits"`
				Added   int     `json:"lines_added"`
				Removed int     `json:"lines_removed"`
				Percent float64 `json:"churn_percent"`
			} `json:"churn"`
		} `json:"files"`
		Issues []struct {
			Type     string   `json:"type"`
			File     string   `json:"file"`
			Projects []string `json:"projects"`
		} `json:"issues"`
		Churn *struct {
			Days         int  `json:"days"`
			Commits      int  `json:"commits"`
			ShallowClone bool `json:"shallow_clone"`
			FilesChanged int  `json:"files_changed"`
			TopFiles     []struct {
				Path string `json:"path"`
			} `json:"top_files"`
		} `json:"churn"`
	} `json:"result"`
}

func (r churnReport) highChurn() []string {
	var files []string
	for _, issue := range r.Result.Issues {
		if issue.Type == "high_churn" {
			files = append(files, filepath.ToSlash(issue.File))
		}
	}
	return files
}

func churnJSON(t *testing.T, dir string, args ...string) (churnReport, cliResult) {
	t.Helper()
	res := runCRA(t, dir, append([]string{"--enable-coverage=false", "-f", "json"}, args...)...)
	require.Zero(t, res.exitCode, res.stderr)
	var doc churnReport
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	return doc, res
}

func TestChurnCLI_RealRepository(t *testing.T) {
	dir := churnRepo(t, 4)
	doc, _ := churnJSON(t, dir)
	churn := doc.Result.Churn
	require.NotNil(t, churn)
	assert.Equal(t, 90, churn.Days)
	assert.Equal(t, 5, churn.Commits)
	assert.Equal(t, "util.go", filepath.Base(churn.TopFiles[0].Path))
	assert.Equal(t, []string{"util.go"}, doc.highChurn())
	for _, file := range doc.Result.Files {
		require.NotNil(t, file.Churn, file.Path)
		if filepath.Base(file.Path) == "util.go" {
			assert.Equal(t, 5, file.Churn.Commits)
			assert.Greater(t, file.Churn.Percent, 300.0)
		} else {
			assert.Equal(t, 1, file.Churn.Commits, file.Path)
		}
	}

	res := runCRA(t, dir, "--enable-coverage=false", "--fail-on", "warning")
	assert.Equal(t, runCRA(t, dir, "--enable-coverage=false", "--fail-on", "warning", "--enable-churn=false").exitCode, res.exitCode,
		"high churn alone doesn't fail a build")
	for _, format := range []string{"console", "markdown", "html", "sarif"} {
		assert.Contains(t, runCRA(t, dir, "--enable-coverage=false", "-f", format).stdout, "high churn for its size: 5 commits", format)
	}
}

func TestChurnCLI_Flags(t *testing.T) {
	dir := churnRepo(t, 4)

	doc, _ := churnJSON(t, dir, "--enable-churn=false")
	assert.Nil(t, doc.Result.Churn)

	doc, _ = churnJSON(t, dir, "--churn-max-commits", "2")
	assert.Equal(t, 2, doc.Result.Churn.Commits)
	assert.Equal(t, 1, doc.Result.Churn.FilesChanged)

	doc, _ = churnJSON(t, dir, "--churn-days", "0", "--churn-threshold", "0")
	assert.Equal(t, 0, doc.Result.Churn.Days)
	assert.Empty(t, doc.highChurn())

	res := runCRA(t, dir, "--churn-days", "-1")
	assert.Equal(t, 3, res.exitCode)
	assert.Contains(t, res.stderr, "--churn-days can't be negative")
}

func TestChurnCLI_ConfigFile(t *testing.T) {
	dir := churnRepo(t, 4)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("analysis:\n  churn_exclude_patterns: [\"util.go\"]\n"), 0o644))
	doc, _ := churnJSON(t, dir)
	assert.Empty(t, doc.highChurn())
	for _, file := range doc.Result.Files {
		assert.Equal(t, filepath.Base(file.Path) == "util.go", file.Churn == nil, file.Path)
	}
}

func TestChurnCLI_PartialRunsLeaveItOut(t *testing.T) {
	dir := churnRepo(t, 4)
	for _, flag := range []string{"--quick", "--since=HEAD~1"} {
		doc, res := churnJSON(t, dir, flag)
		assert.Nil(t, doc.Result.Churn, flag)
		assert.NotContains(t, res.stderr, "churn", flag)
	}
}

func TestChurnCLI_WithoutUsableHistory(t *testing.T) {
	dir := churnRepo(t, 4)

	shallow := filepath.Join(t.TempDir(), "shallow")
	gitCLI(t, dir, "clone", "-q", "--depth=1", "file://"+filepath.ToSlash(dir), shallow)
	doc, res := churnJSON(t, shallow)
	assert.Nil(t, doc.Result.Churn, "one commit says nothing, and looks as if it added every file")
	assert.Contains(t, res.stderr, "Note: code churn skipped")
	assert.Contains(t, res.stderr, "fetch-depth: 0")

	gitCLI(t, shallow, "fetch", "-q", "--depth=3")
	doc, res = churnJSON(t, shallow)
	assert.True(t, doc.Result.Churn.ShallowClone)
	assert.Equal(t, 2, doc.Result.Churn.Commits)
	assert.Contains(t, res.stderr, "Note: code churn covers only 2 commits")

	require.NoError(t, os.RemoveAll(filepath.Join(dir, ".git")))
	doc, res = churnJSON(t, dir)
	assert.Nil(t, doc.Result.Churn)
	assert.NotContains(t, res.stderr, "churn", "nothing is wrong outside git")
}

func TestChurnCLI_SeveralProjects(t *testing.T) {
	dir := writeMonorepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(`projects:
  - path: services/api
    shared: [libs/common]
    analysis:
      churn_threshold: 100
  - path: worker
`), 0o644))
	gitCLI(t, dir, "init", "-q")
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "initial")
	for i := range 3 {
		appendTo(t, filepath.Join(dir, "libs", "common", "common.go"), fmt.Sprintf("// %d\n", i))
		appendTo(t, filepath.Join(dir, "worker", "app.py"), fmt.Sprintf("# %d\n", i))
		gitCLI(t, dir, "commit", "-q", "-am", "change")
	}

	for _, args := range [][]string{{"--project", "all"}, {"--project", "services/api"}} {
		doc, _ := churnJSON(t, dir, append(args, "--churn-max-commits", "0")...)
		require.NotNil(t, doc.Result.Churn, args)
		assert.Equal(t, 4, doc.Result.Churn.Commits, args)
		for _, file := range doc.Result.Files {
			want := map[string]int{"common.go": 4, "app.py": 4, "api.go": 1}[filepath.Base(file.Path)]
			assert.Equal(t, want, file.Churn.Commits, file.Path)
		}
	}
	doc, _ := churnJSON(t, dir, "--project", "all", "--churn-threshold", "50")
	assert.ElementsMatch(t, []string{"libs/common/common.go", "worker/app.py"}, doc.highChurn())
}
