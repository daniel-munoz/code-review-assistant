package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type maintainabilityDoc struct {
	Result struct {
		Files []struct {
			Path            string   `json:"path"`
			Language        string   `json:"language"`
			Maintainability *float64 `json:"maintainability"`
		} `json:"files"`
		Issues []struct {
			Type      string `json:"type"`
			Function  string `json:"function"`
			Severity  string `json:"severity"`
			Threshold int    `json:"threshold"`
		} `json:"issues"`
		Maintainability *struct {
			Score           float64 `json:"score"`
			LowestFunctions []struct {
				Function string `json:"function"`
			} `json:"lowest_functions"`
		} `json:"maintainability"`
	} `json:"result"`
}

func (d maintainabilityDoc) flagged() []string {
	var functions []string
	for _, issue := range d.Result.Issues {
		if issue.Type == "low_maintainability" {
			functions = append(functions, issue.Function)
		}
	}
	return functions
}

func maintainabilityJSON(t *testing.T, dir string, args ...string) maintainabilityDoc {
	t.Helper()
	res := runCRA(t, dir, append([]string{"--quick", "-f", "json"}, args...)...)
	require.Zero(t, res.exitCode, res.stderr)
	var doc maintainabilityDoc
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	return doc
}

// maintainabilityRepo has a function that scores below 65, and one that scores
// a little above it.
func maintainabilityRepo(t *testing.T) string {
	t.Helper()
	dir := fixtureRepo(t)
	code := "package sample\n" + branchy("Hard", 60) + branchy("Fair", 20)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "hard.go"), []byte(code), 0o644))
	gitCLI(t, dir, "add", "-A")
	return dir
}

func TestMaintainabilityCLI_Limit(t *testing.T) {
	dir := maintainabilityRepo(t)
	doc := maintainabilityJSON(t, dir)
	require.NotNil(t, doc.Result.Maintainability)
	assert.Equal(t, "Hard", doc.Result.Maintainability.LowestFunctions[0].Function)
	assert.Equal(t, []string{"Hard"}, doc.flagged())

	assert.Contains(t, maintainabilityJSON(t, dir, "--min-maintainability=80").flagged(), "Fair")
	assert.Empty(t, maintainabilityJSON(t, dir, "--min-maintainability=0").flagged(), "0 turns the warning off")
	assert.Contains(t, maintainabilityJSON(t, dir, "--preset=strict").flagged(), "Fair")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("analysis:\n  min_maintainability: 0\n"), 0o644))
	assert.Empty(t, maintainabilityJSON(t, dir, "--config=config.yaml").flagged())
	assert.Equal(t, []string{"Hard"}, maintainabilityJSON(t, dir, "--config=config.yaml", "--min-maintainability=65").flagged(), "the flag wins")
}

func TestMaintainabilityCLI_InvalidLimit(t *testing.T) {
	for _, limit := range []string{"-1", "101"} {
		res := runCRA(t, "testdata/sample", "--min-maintainability="+limit)
		assert.Equal(t, 3, res.exitCode)
		assert.Contains(t, res.stderr, "--min-maintainability must be between 0 and 100")
	}
}

func TestMaintainabilityCLI_FailOn(t *testing.T) {
	dir := t.TempDir()
	code := "package sample\n" + branchy("Hard", 60)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "hard.go"), []byte(code), 0o644))
	args := []string{"--language=go", "--quick", "--long-function-threshold=1000", "--complexity-threshold=1000"}
	assert.NotZero(t, runCRA(t, dir, append(args, "--fail-on=warning")...).exitCode)
	assert.Zero(t, runCRA(t, dir, append(args, "--fail-on=error")...).exitCode)
	assert.Zero(t, runCRA(t, dir, append(args, "--fail-on=warning", "--min-maintainability=0")...).exitCode)
}

func TestMaintainabilityCLI_StagedReadsOnlyTheChange(t *testing.T) {
	doc := maintainabilityJSON(t, maintainabilityRepo(t), "--staged")
	require.Len(t, doc.Result.Files, 1)
	require.NotNil(t, doc.Result.Maintainability)
	assert.InDelta(t, *doc.Result.Files[0].Maintainability, doc.Result.Maintainability.Score, 1e-9)
}

func TestMaintainabilityCLI_EveryLanguage(t *testing.T) {
	doc := maintainabilityJSON(t, "testdata/polyglot", "--language=all")
	scored := map[string]bool{}
	for _, file := range doc.Result.Files {
		if file.Maintainability != nil {
			scored[file.Language] = true
		}
	}
	assert.Subset(t, scored, map[string]bool{"go": true, "python": true, "javascript": true})
}
