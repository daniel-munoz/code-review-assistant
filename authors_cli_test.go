package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func commitSigned(t *testing.T, dir, name, email string) {
	t.Helper()
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "-c", "user.name="+name, "-c", "user.email="+email, "commit", "-q", "-m", "change")
}

// authorRepo has two commits by Ana Núñez, with different addresses, and one by
// Luis Vega. Each one has an issue.
func authorRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module example.com/m\n\ngo 1.24\n")
	write(t, dir, "a.go", "package m\n\n"+sixParams)
	gitCLI(t, dir, "init", "-q")
	commitSigned(t, dir, "Ana Núñez", "ana@home.example")
	appendTo(t, filepath.Join(dir, "a.go"), number)
	commitSigned(t, dir, "Luis Vega", "luis@home.example")
	write(t, dir, "b.go", "package m\n\nfunc H() int { return 777 }\n")
	commitSigned(t, dir, "ana núñez", "ana@work.example")
	return dir
}

type authorReport struct {
	Result struct {
		Files []struct {
			Path   string
			Owners []struct {
				Author  string
				Percent float64
			}
		}
		Authors *struct {
			Active  map[string]int
			Authors []struct {
				Author       string
				Commits      int
				FilesTouched int `json:"files_touched"`
				LinesOwned   int `json:"lines_owned"`
			}
			Uncommitted int  `json:"uncommitted_lines"`
			Unknown     int  `json:"unknown_lines"`
			Shallow     bool `json:"shallow_clone"`
		}
	}
}

func authorJSON(t *testing.T, dir string, args ...string) (authorReport, cliResult) {
	t.Helper()
	res := runCRA(t, dir, append([]string{"--enable-coverage=false", "-f", "json"}, args...)...)
	require.Zero(t, res.exitCode, res.stderr)
	var doc authorReport
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	return doc, res
}

func TestAuthorsCLI_IsOptIn(t *testing.T) {
	dir := authorRepo(t)
	_, res := authorJSON(t, dir)
	assert.NotContains(t, res.stdout, "authors")
	assert.NotContains(t, res.stdout, "owners")

	doc, res := authorJSON(t, dir, "--include-authors")
	assert.NotContains(t, res.stdout, "home.example")
	require.NotNil(t, doc.Result.Authors)
	require.Len(t, doc.Result.Authors.Authors, 2)
	ana := doc.Result.Authors.Authors[0]
	assert.Equal(t, "ana núñez", ana.Author)
	assert.Equal(t, 2, ana.Commits)
	assert.Equal(t, 2, ana.FilesTouched)
	assert.Equal(t, 6, ana.LinesOwned)
	assert.Equal(t, map[string]int{"30": 2, "90": 2, "365": 2}, doc.Result.Authors.Active)
	require.Len(t, doc.Result.Files[0].Owners, 2)
	assert.Equal(t, 60.0, doc.Result.Files[0].Owners[0].Percent)

	write(t, dir, "config.yaml", "analysis:\n  include_authors: true\n")
	for _, format := range []string{"console", "markdown", "html", "sarif", "json"} {
		assert.Contains(t, runCRA(t, dir, "--enable-coverage=false", "-f", format).stdout, "Luis Vega", format)
	}
}

// No format tells who an author is, not even through a commit.
func TestAuthorsCLI_Anonymous(t *testing.T) {
	dir := authorRepo(t)
	log := exec.Command("git", "log", "--format=%h")
	log.Dir = dir
	hashes, err := log.Output()
	require.NoError(t, err)
	secrets := []string{"Núñez", "núñez", "Luis", "Vega", "home.example", "work.example", string(hashes[:7]), string(hashes[8:15]), string(hashes[16:23])}
	for _, args := range [][]string{{"--include-authors", "--include-blame"}, {"--include-blame"}, {"--include-blame", "--quick"}} {
		for _, format := range []string{"console", "markdown", "html", "sarif", "json"} {
			res := runCRA(t, dir, append(args, "--anonymize-authors", "--verbose", "--enable-coverage=false", "-f", format)...)
			assert.Contains(t, res.stdout, "Author 1", "%s %v", format, args)
			assert.Contains(t, res.stdout, "Author 2", "%s %v", format, args)
			for _, secret := range secrets {
				assert.NotContains(t, res.stdout, secret, "%s %v", format, args)
			}
		}
	}
}

func TestAuthorsCLI_PartialRuns(t *testing.T) {
	dir := authorRepo(t)
	for _, flag := range []string{"--quick", "--since=HEAD~1"} {
		doc, res := authorJSON(t, dir, "--include-authors", flag)
		assert.Nil(t, doc.Result.Authors, flag)
		assert.Contains(t, res.stderr, "runs have no author metrics", flag)
	}
}

func TestAuthorsCLI_WithoutUsableHistory(t *testing.T) {
	dir := authorRepo(t)
	shallow := filepath.Join(t.TempDir(), "shallow")
	gitCLI(t, dir, "clone", "-q", "--depth=2", "file://"+filepath.ToSlash(dir), shallow)
	doc, res := authorJSON(t, shallow, "--include-authors")
	assert.True(t, doc.Result.Authors.Shallow)
	assert.Equal(t, 5, doc.Result.Authors.Unknown, "the lines of the oldest commit are not anyone's")
	assert.Contains(t, res.stderr, "Note: author metrics leave out what is older than this shallow clone")
	assert.Contains(t, res.stderr, "fetch-depth: 0")

	require.NoError(t, os.RemoveAll(filepath.Join(dir, ".git")))
	doc, res = authorJSON(t, dir, "--include-authors")
	assert.Nil(t, doc.Result.Authors)
	assert.Contains(t, res.stderr, "Note: author metrics skipped: not a git repository")

	gitCLI(t, dir, "init", "-q")
	doc, _ = authorJSON(t, dir, "--include-authors")
	assert.Empty(t, doc.Result.Authors.Authors, "no commits yet")
	assert.Equal(t, 8, doc.Result.Authors.Uncommitted)
}

// A file that projects share counts once.
func TestAuthorsCLI_SeveralProjectsAndLanguages(t *testing.T) {
	dir := writeMonorepo(t)
	write(t, dir, "config.yaml", "projects:\n  - path: services/api\n    shared: [libs/common]\n  - path: services/broken\n    shared: [libs/common]\n")
	gitCLI(t, dir, "init", "-q")
	commitSigned(t, dir, "Ana Núñez", "ana@home.example")
	for _, args := range [][]string{{"--project", "all"}, {"--project", "services/broken"}, {"--language", "all"}} {
		doc, _ := authorJSON(t, dir, append(args, "--include-authors")...)
		require.Len(t, doc.Result.Authors.Authors, 1, args)
		assert.Equal(t, len(doc.Result.Files), doc.Result.Authors.Authors[0].FilesTouched, args)
		for _, file := range doc.Result.Files {
			require.Len(t, file.Owners, 1, file.Path)
			assert.Equal(t, 100.0, file.Owners[0].Percent)
		}
	}
}
