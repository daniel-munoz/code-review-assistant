package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// copyPolyglot copies the fixture out of the repository, so that git finds no
// history around it.
func copyPolyglot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.CopyFS(dir, os.DirFS(filepath.Join("testdata", "polyglot"))))
	return dir
}

func TestLanguagesCLI_JSON(t *testing.T) {
	res := runCRA(t, copyPolyglot(t), "--language", "all", "--enable-coverage=false", "-f", "json")
	require.Zero(t, res.exitCode, res.stderr)

	var doc struct {
		Result struct {
			TotalFiles int `json:"total_files"`
			Languages  []struct {
				Language   string `json:"language"`
				TotalFiles int    `json:"total_files"`
				IssueCount int    `json:"issue_count"`
			} `json:"languages"`
			Issues []struct {
				Language string `json:"language"`
			} `json:"issues"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))

	files, issues := map[string]int{}, 0
	for _, l := range doc.Result.Languages {
		files[l.Language] = l.TotalFiles
		issues += l.IssueCount
	}
	assert.Equal(t, map[string]int{"go": 2, "javascript": 2, "python": 1}, files)
	assert.Equal(t, 5, doc.Result.TotalFiles)
	assert.Len(t, doc.Result.Issues, issues)
	for _, issue := range doc.Result.Issues {
		assert.NotEmpty(t, issue.Language)
	}
}

func TestLanguagesCLI_FailOnSeesEveryLanguage(t *testing.T) {
	dir := copyPolyglot(t)
	args := []string{"--language", "all", "--quick", "--fail-on", "warning", "--exclude", "**/*.go"}

	assert.Equal(t, 1, runCRA(t, dir, args...).exitCode, "app.ts has a function with too many parameters")
	assert.Equal(t, 0, runCRA(t, dir, append(args, "--exclude", "web/**")...).exitCode)
}

func TestLanguagesCLI_FromConfigFile(t *testing.T) {
	dir := copyPolyglot(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("language: all\nanalysis:\n  enable_coverage: false\n"), 0o644))

	res := runCRA(t, dir)

	require.Zero(t, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, "LANGUAGES")
}

func TestLanguagesCLI_DepGraphNeedsOneLanguage(t *testing.T) {
	res := runCRA(t, copyPolyglot(t), "--language", "all", "--dep-graph-format", "dot")

	assert.Equal(t, 3, res.exitCode)
	assert.Contains(t, res.stderr, "--dep-graph-format needs a single language")
}
