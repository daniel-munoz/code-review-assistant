package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	sixParams = "func F(a, b, c, d, e, f int) int { return a }\n"
	number    = "\nfunc G() int { return 4242 }\n"
)

func commitBy(t *testing.T, dir, author string) string {
	t.Helper()
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "-c", "user.name="+author, "commit", "-q", "-m", "change by "+author)
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = dir
	out, err := cmd.Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

// blameRepo has an issue by Ana in a.go, which is renamed later, and one by Luis.
func blameRepo(t *testing.T) (dir, ana, luis string) {
	t.Helper()
	dir = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m\n\ngo 1.24\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package m\n\n"+sixParams), 0o644))
	gitCLI(t, dir, "init", "-q")
	ana = commitBy(t, dir, "Ana")
	require.NoError(t, os.Rename(filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")))
	commitBy(t, dir, "Eva")
	appendTo(t, filepath.Join(dir, "b.go"), number)
	return dir, ana, commitBy(t, dir, "Luis")
}

type blameReport struct {
	Result struct {
		Issues []struct {
			Type  string `json:"type"`
			File  string `json:"file"`
			Blame *struct {
				Introduced *blameChange
				Last       *blameChange `json:"last_changed"`
			} `json:"blame"`
		} `json:"issues"`
		Blame *struct {
			Authors []struct {
				Author string `json:"author"`
				Issues int    `json:"issues"`
			} `json:"authors"`
			Uncommitted int `json:"uncommitted_issues"`
			Unknown     int `json:"unknown_issues"`
		} `json:"blame"`
	} `json:"result"`
}

type blameChange struct {
	Commit, Author, Date string
	Uncommitted          bool
}

// introducers returns who introduced the issue of each type: a commit,
// "uncommitted" or "unknown".
func (r blameReport) introducers() map[string]string {
	found := map[string]string{}
	for _, issue := range r.Result.Issues {
		switch {
		case issue.File == "":
		case issue.Blame == nil || issue.Blame.Introduced == nil:
			found[issue.Type] = "unknown"
		case issue.Blame.Introduced.Uncommitted:
			found[issue.Type] = "uncommitted"
		default:
			found[issue.Type] = issue.Blame.Introduced.Commit
		}
	}
	return found
}

func blameJSON(t *testing.T, dir string, args ...string) (blameReport, cliResult) {
	t.Helper()
	res := runCRA(t, dir, append([]string{"--enable-coverage=false", "--enable-churn=false", "-f", "json"}, args...)...)
	require.Zero(t, res.exitCode, res.stderr)
	var doc blameReport
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	return doc, res
}

func TestBlameCLI_IsOptIn(t *testing.T) {
	dir, ana, luis := blameRepo(t)
	_, res := blameJSON(t, dir)
	assert.NotContains(t, res.stdout, "blame")

	doc, _ := blameJSON(t, dir, "--include-blame")
	assert.Equal(t, map[string]string{"too_many_parameters": ana, "magic_number": luis}, doc.introducers())
	require.NotNil(t, doc.Result.Blame)
	assert.Len(t, doc.Result.Blame.Authors, 2)
	assert.Regexp(t, `^\d{4}-\d\d-\d\dT`, doc.Result.Issues[0].Blame.Last.Date)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("analysis:\n  include_blame: true\n"), 0o644))
	doc, _ = blameJSON(t, dir)
	assert.NotNil(t, doc.Result.Blame)

	for _, format := range []string{"console", "markdown", "html", "sarif"} {
		out := runCRA(t, dir, "--enable-coverage=false", "-f", format).stdout
		assert.Contains(t, out, "Ana", format)
		assert.Contains(t, out, ana[:7], format)
	}
}

func TestBlameCLI_PartialRuns(t *testing.T) {
	dir, ana, luis := blameRepo(t)
	want := map[string]string{"too_many_parameters": ana, "magic_number": luis}
	for _, flag := range []string{"--quick", "--since=HEAD~1"} {
		doc, _ := blameJSON(t, dir, "--include-blame", flag)
		assert.Equal(t, want, doc.introducers(), flag)
	}
	doc, _ := blameJSON(t, dir, "--include-blame", "--since=HEAD~1", "--changed-lines")
	assert.Equal(t, map[string]string{"magic_number": luis}, doc.introducers())

	res := runCRA(t, dir, "--include-blame", "--dep-graph-format", "dot")
	assert.Zero(t, res.exitCode, res.stderr)
}

// The staged content decides which line an issue is on, not the file on disk.
func TestBlameCLI_Staged(t *testing.T) {
	dir, ana, _ := blameRepo(t)
	file := filepath.Join(dir, "b.go")
	require.NoError(t, os.WriteFile(file, []byte("package m\n\n// staged\n\n"+sixParams+number+"\nfunc H() int { return 777 }\n"), 0o644))
	gitCLI(t, dir, "add", "-A")
	require.NoError(t, os.WriteFile(file, []byte("package m\n"), 0o644))

	doc, _ := blameJSON(t, dir, "--include-blame", "--staged")
	assert.Equal(t, ana, doc.introducers()["too_many_parameters"])
	assert.Equal(t, 1, doc.Result.Blame.Uncommitted)
}

func TestBlameCLI_WithoutUsableHistory(t *testing.T) {
	dir, ana, luis := blameRepo(t)
	shallow := filepath.Join(t.TempDir(), "shallow")
	gitCLI(t, dir, "clone", "-q", "--depth=2", "file://"+filepath.ToSlash(dir), shallow)
	doc, res := blameJSON(t, shallow, "--include-blame")
	assert.Equal(t, map[string]string{"too_many_parameters": "unknown", "magic_number": luis}, doc.introducers(), "not "+ana)
	assert.Equal(t, 1, doc.Result.Blame.Unknown)
	assert.Contains(t, res.stderr, "Note: 1 issue is older than this shallow clone")
	assert.Contains(t, res.stderr, "fetch-depth: 0")

	require.NoError(t, os.RemoveAll(filepath.Join(dir, ".git")))
	doc, res = blameJSON(t, dir, "--include-blame")
	assert.Nil(t, doc.Result.Blame)
	assert.Contains(t, res.stderr, "Note: blame skipped: not a git repository")
}

func TestBlameCLI_SeveralProjects(t *testing.T) {
	dir := writeMonorepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("projects:\n  - path: services/api\n    shared: [libs/common]\n  - path: services/broken\n    shared: [libs/common]\n"), 0o644))
	gitCLI(t, dir, "init", "-q")
	commitBy(t, dir, "Ana")
	for _, args := range [][]string{{"--project", "all"}, {"--project", "services/broken"}, {"--project", "all", "--since=HEAD"}} {
		appendTo(t, filepath.Join(dir, "libs", "common", "common.go"), "// edit\n")
		doc, _ := blameJSON(t, dir, append(args, "--include-blame")...)
		require.NotNil(t, doc.Result.Blame, args)
		require.Len(t, doc.Result.Blame.Authors, 1, args)
		found := 0
		for _, issue := range doc.Result.Issues {
			if issue.File != "" {
				found++
			}
		}
		assert.Equal(t, found, doc.Result.Blame.Authors[0].Issues, "an issue in a shared file counts once: %v", args)
	}
}

func TestBlameCLI_ComparesWithReportsWithoutBlame(t *testing.T) {
	dir, _, _ := blameRepo(t)
	store := []string{"--storage-path", t.TempDir(), "--compare"}
	blameJSON(t, dir, append(store, "--save-report")...)
	_, res := blameJSON(t, dir, append(store, "--include-blame")...)
	assert.Contains(t, res.stdout, `"NewIssues": []`)
}

// Ignored issues don't count for their author, whatever kind of run it is.
func TestBlameCLI_LeavesOutIgnoredIssues(t *testing.T) {
	dir, ana, luis := blameRepo(t)
	write(t, dir, ".cra-ignore", "ignore:\n  - type: too_many_parameters\n    file: b.go\n    function: F\n")
	for name, args := range map[string][]string{
		"full":          nil,
		"all languages": {"--language", "all"},
		"all projects":  {"--project", "all"},
		"diff":          {"--since=HEAD~1"},
	} {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"--include-blame"}, args...)
			doc, _ := blameJSON(t, dir, args...)
			assert.Equal(t, map[string]string{"magic_number": luis}, doc.introducers())
			require.Len(t, doc.Result.Blame.Authors, 1)
			assert.Equal(t, "Luis", doc.Result.Blame.Authors[0].Author)
			assert.Zero(t, doc.Result.Blame.Unknown)

			doc, _ = blameJSON(t, dir, append(args, "--no-ignore")...)
			assert.Equal(t, map[string]string{"too_many_parameters": ana, "magic_number": luis}, doc.introducers())
			assert.Len(t, doc.Result.Blame.Authors, 2)
		})
	}
}
