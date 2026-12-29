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

// branchy returns a Go function with the given complexity.
func branchy(name string, complexity int) string {
	return fmt.Sprintf("\nfunc %s(n int) int {\n%s\treturn n\n}\n", name, strings.Repeat("\tif n > 1 {\n\t\tn--\n\t}\n", complexity-1))
}

type hotspotDoc struct {
	Result struct {
		Files []struct {
			Path    string `json:"path"`
			Hotspot *struct {
				Score float64 `json:"score"`
			} `json:"hotspot"`
		} `json:"files"`
		Issues []struct {
			Type string `json:"type"`
			File string `json:"file"`
		} `json:"issues"`
		Hotspots *struct {
			ChurnWeight float64 `json:"churn_weight"`
			FilesRanked int     `json:"files_ranked"`
			TopFiles    []struct {
				Path           string `json:"path"`
				ChurnRank      int    `json:"churn_rank"`
				ComplexityRank int    `json:"complexity_rank"`
				Commits        int    `json:"commits"`
				Recommendation string `json:"recommendation"`
			} `json:"top_files"`
		} `json:"hotspots"`
	} `json:"result"`
}

func (d hotspotDoc) flagged() []string {
	var files []string
	for _, issue := range d.Result.Issues {
		if issue.Type == "hotspot" {
			files = append(files, filepath.Base(issue.File))
		}
	}
	return files
}

func hotspotJSON(t *testing.T, dir string, args ...string) hotspotDoc {
	t.Helper()
	res := runCRA(t, dir, append([]string{"--enable-coverage=false", "-f", "json"}, args...)...)
	require.Zero(t, res.exitCode, res.stderr)
	var doc hotspotDoc
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	return doc
}

// hotspotRepo has a complex file that changes often, a simple one that does
// too, and a complex one that doesn't.
func hotspotRepo(t *testing.T) string {
	t.Helper()
	dir := fixtureRepo(t)
	write := func(name, code string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("package sample\n"+code), 0o644))
	}
	write("stable.go", branchy("Stable", 200))
	for i := range 4 {
		write("hot.go", branchy("Hot", 100+i))
		write("busy.go", fmt.Sprintf("\nfunc Busy() int { return %d }\n", i))
		gitCLI(t, dir, "add", "-A")
		gitCLI(t, dir, "commit", "-q", "-m", "change")
	}
	return dir
}

func TestHotspotsCLI_RealRepository(t *testing.T) {
	dir := hotspotRepo(t)
	doc := hotspotJSON(t, dir)
	report := doc.Result.Hotspots
	require.NotNil(t, report)
	assert.Equal(t, len(doc.Result.Files), report.FilesRanked)
	top := report.TopFiles[0]
	assert.Equal(t, "hot.go", filepath.Base(top.Path))
	assert.Equal(t, []int{1, 2, 4}, []int{top.ChurnRank, top.ComplexityRank, top.Commits})
	assert.Equal(t, "Split up Hot (complexity 103, limit 10).", top.Recommendation)
	assert.Equal(t, []string{"hot.go"}, doc.flagged())
	for _, file := range doc.Result.Files {
		assert.NotNil(t, file.Hotspot, file.Path)
	}
	for _, format := range []string{"console", "markdown", "html", "sarif"} {
		assert.Contains(t, runCRA(t, dir, "--enable-coverage=false", "-f", format).stdout, "File is a hotspot: 4 commits", format)
	}
}

func TestHotspotsCLI_Settings(t *testing.T) {
	dir := hotspotRepo(t)
	doc := hotspotJSON(t, dir, "--hotspot-threshold", "0", "--hotspot-count", "1")
	assert.Empty(t, doc.flagged())
	assert.Len(t, doc.Result.Hotspots.TopFiles, 1)
	assert.Empty(t, hotspotJSON(t, dir, "--hotspot-threshold", "99").flagged())

	for _, flag := range []string{"--enable-churn=false", "--quick", "--since=HEAD~1"} {
		doc := hotspotJSON(t, dir, flag)
		assert.Nil(t, doc.Result.Hotspots, flag)
		assert.Empty(t, doc.flagged(), flag)
	}

	for _, bad := range [][]string{{"--hotspot-threshold", "101"}, {"--hotspot-threshold", "-1"}, {"--hotspot-count", "0"}} {
		res := runCRA(t, dir, bad...)
		assert.Equal(t, 3, res.exitCode, bad)
		assert.Contains(t, res.stderr, bad[0], bad)
	}

	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("analysis:\n  hotspot_churn_weight: 0.1\n  hotspot_complexity_weight: 10\n"), 0o644))
	doc = hotspotJSON(t, dir)
	assert.Equal(t, 0.1, doc.Result.Hotspots.ChurnWeight)
	assert.Equal(t, "stable.go", filepath.Base(doc.Result.Hotspots.TopFiles[0].Path), "complexity decides")
}

// All languages and projects are ranked in one list.
func TestHotspotsCLI_SeveralProjects(t *testing.T) {
	dir := writeMonorepo(t)
	gitCLI(t, dir, "init", "-q")
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "initial")
	appendTo(t, filepath.Join(dir, "worker", "app.py"), "\ndef pick(n):\n"+strings.Repeat("    if n > 1:\n        n -= 1\n", 15)+"    return n\n")
	gitCLI(t, dir, "commit", "-q", "-am", "change")

	for _, args := range [][]string{{"--project", "all"}, {"--language", "all"}} {
		doc := hotspotJSON(t, dir, args...)
		require.NotNil(t, doc.Result.Hotspots, args)
		assert.Equal(t, len(doc.Result.Files), doc.Result.Hotspots.FilesRanked, args)
		assert.Equal(t, "app.py", filepath.Base(doc.Result.Hotspots.TopFiles[0].Path), args)
		first := 0
		for _, file := range doc.Result.Files {
			if file.Hotspot.Score == 100 {
				first++
			}
		}
		assert.Equal(t, 1, first, "one list, not one for each language: %v", args)
	}
	doc := hotspotJSON(t, dir, "--project", "worker")
	require.NotNil(t, doc.Result.Hotspots)
	assert.Equal(t, len(doc.Result.Files), doc.Result.Hotspots.FilesRanked)
}
