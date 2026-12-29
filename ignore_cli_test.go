package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const twoWarnings = `package a

func F(a, b, c, d, e, f, g int) int { return a + b + c + d + e + f + g }

func G(a, b, c, d, e, f, g int) int { return a + b + c + d + e + f + g }

// Enough comments,
// so that nothing else is reported.
`

const ignoreF = "ignore:\n  - type: too_many_parameters\n    file: a/a.go\n    function: F\n"

func ignoreRepo(t *testing.T) string {
	t.Helper()
	dir := fixtureRepo(t)
	entries, err := filepath.Glob(filepath.Join(dir, "*.go"))
	require.NoError(t, err)
	for _, file := range entries {
		require.NoError(t, os.Remove(file))
	}
	write(t, dir, "a/a.go", twoWarnings)
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "two warnings")
	return dir
}

// functionsOf returns the functions of the reported issues, and ignored_issues
// (nil if absent).
func functionsOf(t *testing.T, stdout string) (functions []string, ignored any) {
	t.Helper()
	var doc struct {
		Result map[string]any `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(stdout), &doc), stdout)
	for _, issue := range doc.Result["issues"].([]any) {
		if issue := issue.(map[string]any); issue["type"] == "too_many_parameters" {
			functions = append(functions, issue["function"].(string))
		}
	}
	return functions, doc.Result["ignored_issues"]
}

func TestIgnore_EveryKindOfRun(t *testing.T) {
	dir := ignoreRepo(t)
	for name, args := range map[string][]string{
		"full":          nil,
		"quick":         {"--quick"},
		"all languages": {"--language", "all"},
		"all projects":  {"--project", "all"},
		"diff":          {"--since=HEAD~1"},
		"changed lines": {"--since=HEAD~1", "--changed-lines", "--language", "all"},
	} {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"--enable-coverage=false", "-f", "json"}, args...)
			require.NoError(t, os.RemoveAll(filepath.Join(dir, ".cra-ignore")))
			before := runCRA(t, dir, args...)
			functions, ignored := functionsOf(t, before.stdout)
			assert.Equal(t, []string{"F", "G"}, functions)
			assert.Nil(t, ignored, "absent when nothing is ignored")

			write(t, dir, ".cra-ignore", ignoreF)
			after := runCRA(t, dir, args...)
			functions, ignored = functionsOf(t, after.stdout)
			assert.Equal(t, []string{"G"}, functions)
			assert.EqualValues(t, 1, ignored)

			functions, ignored = functionsOf(t, runCRA(t, dir, append(args, "--no-ignore")...).stdout)
			assert.Equal(t, []string{"F", "G"}, functions)
			assert.Nil(t, ignored)
		})
	}
}

func TestIgnore_ReportsAndExitCode(t *testing.T) {
	dir := ignoreRepo(t)
	write(t, dir, ".cra-ignore", "ignore:\n  - type: too_many_parameters\n")
	out := runCRA(t, dir, "--quick", "--fail-on=warning")
	assert.Equal(t, 0, out.exitCode, out.stdout)
	assert.Contains(t, out.stdout, "Ignored: 2 issues (.cra-ignore)")
	assert.Contains(t, runCRA(t, dir, "--quick", "-f", "markdown").stdout, "**Ignored:** 2 issues (.cra-ignore)")
	assert.Contains(t, runCRA(t, dir, "--quick", "-f", "html").stdout, "2 issues (.cra-ignore)")
	assert.Equal(t, 1, runCRA(t, dir, "--quick", "--fail-on=warning", "--no-ignore").exitCode)

	write(t, dir, ".cra-ignore", "ignore:\n  - file: a/a.go\n")
	out = runCRA(t, dir, "--quick")
	assert.Equal(t, 3, out.exitCode)
	assert.Contains(t, out.stderr, "an entry needs a type")
	assert.Equal(t, 0, runCRA(t, dir, "--quick", "--no-ignore").exitCode)
}

// Issues outside the changed lines count neither as reported nor as ignored.
func TestIgnore_ChangedLinesOnly(t *testing.T) {
	dir := ignoreRepo(t)
	write(t, dir, ".cra-ignore", ignoreF)
	write(t, dir, "a/a.go", twoWarnings+"\n// Changed\n")
	functions, ignored := functionsOf(t, runCRA(t, dir, "--since=HEAD", "--changed-lines", "--diff-context=0", "-f", "json").stdout)
	assert.Empty(t, functions)
	assert.Nil(t, ignored)
}

func TestIgnore_CompareDoesNotCallItFixed(t *testing.T) {
	dir, store := ignoreRepo(t), t.TempDir()
	args := []string{"--enable-coverage=false", "--save-report", "--compare", "--verbose", "--storage-path", store}
	runCRA(t, dir, args...)
	write(t, dir, ".cra-ignore", ignoreF)
	out := runCRA(t, dir, args...)
	assert.Contains(t, out.stdout, "Ignored: 1 issue (.cra-ignore)")
	assert.NotContains(t, out.stdout, "Fixed 1 issue(s)")
}

// Past commits use today's list, not the one they had.
func TestIgnore_TrendsOverCommits(t *testing.T) {
	dir := ignoreRepo(t)
	write(t, dir, ".cra-ignore", "not a list")
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "broken list")
	counts := func() []any {
		out, ok := run(t, dir, craBinary(t), "trends", "--commits", "2", "-f", "json")
		require.True(t, ok, out)
		var doc struct {
			Runs []struct {
				Metrics map[string]any `json:"metrics"`
			} `json:"runs"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &doc), out)
		var counts []any
		for _, r := range doc.Runs {
			counts = append(counts, r.Metrics["issue_count"])
		}
		return counts
	}
	require.NoError(t, os.Remove(filepath.Join(dir, ".cra-ignore")))
	before := counts()
	write(t, dir, ".cra-ignore", ignoreF)
	after := counts()
	require.Len(t, after, 2)
	for i := range after {
		assert.Equal(t, before[i].(float64)-1, after[i])
	}
}
