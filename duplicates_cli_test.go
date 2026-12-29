package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sumOf returns a file with a function of 10 lines and about 60 tokens.
func sumOf(name string) string {
	return "package sample\n\nfunc " + name + `(items []int, limit int) (int, bool) {
	sum, found := 0, false
	for i, item := range items {
		if item > limit && i < len(items) || item == -1 {
			sum += item * i
			found = true
		}
	}
	return sum, found && sum != limit
}
`
}

type duplicatesDoc struct {
	Result struct {
		Duplicates *struct {
			MinLines  int     `json:"min_lines"`
			MinTokens int     `json:"min_tokens"`
			Percent   float64 `json:"percent"`
			Groups    []struct {
				Places []struct {
					File string `json:"file"`
				} `json:"places"`
			} `json:"groups"`
		} `json:"duplicates"`
	} `json:"result"`
}

func duplicatesJSON(t *testing.T, dir string, args ...string) duplicatesDoc {
	t.Helper()
	res := runCRA(t, dir, append([]string{"--enable-coverage=false", "-f", "json"}, args...)...)
	require.Zero(t, res.exitCode, res.stderr)
	var doc duplicatesDoc
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	return doc
}

func duplicatesRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitCLI(t, dir, "init", "-q")
	write(t, dir, "go.mod", "module example.com/sample\n")
	write(t, dir, "one.go", sumOf("One"))
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "first")
	write(t, dir, "two.go", sumOf("Two"))
	gitCLI(t, dir, "add", "-A")
	return dir
}

func TestDuplicatesCLI_Settings(t *testing.T) {
	dir := duplicatesRepo(t)
	report := duplicatesJSON(t, dir).Result.Duplicates
	require.NotNil(t, report)
	assert.Equal(t, []int{5, 50}, []int{report.MinLines, report.MinTokens})
	require.Len(t, report.Groups, 1)
	assert.Len(t, report.Groups[0].Places, 2)
	assert.Positive(t, report.Percent)

	assert.Empty(t, duplicatesJSON(t, dir, "--duplicate-min-lines=12").Result.Duplicates.Groups)
	assert.Empty(t, duplicatesJSON(t, dir, "--duplicate-min-tokens=100").Result.Duplicates.Groups)
	relaxed := duplicatesJSON(t, dir, "--preset=relaxed").Result.Duplicates
	assert.Equal(t, []int{10, 100}, []int{relaxed.MinLines, relaxed.MinTokens})

	write(t, dir, "config.yaml", "analysis:\n  enable_duplicates: false\n")
	assert.Nil(t, duplicatesJSON(t, dir, "--config=config.yaml").Result.Duplicates)
	assert.NotNil(t, duplicatesJSON(t, dir, "--config=config.yaml", "--enable-duplicates").Result.Duplicates, "the flag wins")
}

func TestDuplicatesCLI_Diff(t *testing.T) {
	dir := duplicatesRepo(t)
	assert.Nil(t, duplicatesJSON(t, dir, "--staged").Result.Duplicates)
	assert.Len(t, duplicatesJSON(t, dir, "--staged", "--with-duplicates").Result.Duplicates.Groups, 1)
}

func TestDuplicatesCLI_NeverFailsTheRun(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "one.go", sumOf("One"))
	write(t, dir, "two.go", sumOf("Two"))
	res := runCRA(t, dir, "--language=go", "--enable-coverage=false", "--fail-on=warning")
	assert.Contains(t, res.stdout, "[INFO] Similar code is in two.go:3-12")
	assert.Zero(t, res.exitCode)
}

func TestDuplicatesCLI_InvalidFlags(t *testing.T) {
	for args, message := range map[[2]string]string{
		{"--duplicate-min-lines=0"}:      "--duplicate-min-lines must be at least 1",
		{"--duplicate-min-tokens=-1"}:    "--duplicate-min-tokens must be at least 1",
		{"--quick", "--with-duplicates"}: "with-duplicates",
	} {
		given := []string{args[0]}
		if args[1] != "" {
			given = append(given, args[1])
		}
		res := runCRA(t, "testdata/sample", given...)
		assert.Equal(t, 3, res.exitCode, args)
		assert.Contains(t, res.stderr, message)
	}
}
