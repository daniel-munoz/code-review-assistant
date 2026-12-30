package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runTrends runs "trends ." in dir with a home directory of its own.
func runTrends(t *testing.T, dir string, args ...string) cliResult {
	t.Helper()
	cmd := exec.Command(craBinary(t), append([]string{"trends", "."}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		require.IsType(t, &exec.ExitError{}, err)
	}
	return cliResult{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
}

func TestTrendsCLI_StoredRuns(t *testing.T) {
	for _, backend := range []string{"file", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			dir := fixtureRepo(t)
			store := []string{"--storage-backend=" + backend, "--storage-path=./st"}

			none := runTrends(t, dir, store...)
			assert.Equal(t, 0, none.exitCode, none.stderr)
			assert.Contains(t, none.stdout, "no stored runs for "+dir)

			for i := 0; i < 3; i++ {
				res := runCRA(t, dir, append(store, "--save-report", "--enable-coverage=false")...)
				require.Equal(t, 0, res.exitCode, res.stderr)
				appendTo(t, filepath.Join(dir, "large.go"), strings.Repeat("// More.\n", 100))
				gitCLI(t, dir, "commit", "-qam", "more")
			}

			res := runTrends(t, dir, append(store, "--last", "2", "--format=json")...)
			require.Equal(t, 0, res.exitCode, res.stderr)
			var got struct {
				Runs []struct {
					GitCommit string `json:"git_commit"`
					Metrics   struct {
						Coverage   *float64 `json:"coverage"`
						TotalLines float64  `json:"total_lines"`
					} `json:"metrics"`
				} `json:"runs"`
				Trends map[string]struct {
					Direction string `json:"direction"`
				} `json:"trends"`
			}
			require.NoError(t, json.Unmarshal([]byte(res.stdout), &got), res.stdout)
			require.Len(t, got.Runs, 2)
			assert.NotEqual(t, got.Runs[0].GitCommit, got.Runs[1].GitCommit)
			assert.Greater(t, got.Runs[1].Metrics.TotalLines, got.Runs[0].Metrics.TotalLines)
			assert.Nil(t, got.Runs[0].Metrics.Coverage)
			assert.Equal(t, "unknown", got.Trends["coverage"].Direction)
			assert.Equal(t, "increasing", got.Trends["total_lines"].Direction)
		})
	}
}

// The storage and threshold settings apply, but the output settings are
// analyze's: trends must not overwrite its report file.
func TestTrendsCLI_Config(t *testing.T) {
	dir := fixtureRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(`output:
  format: sarif
  output_file: report.sarif
storage:
  backend: sqlite
  path: ./st
comparison:
  stable_threshold: 12.5
`), 0o644))

	res := runTrends(t, dir, "-f", "json", "-o", "out/trends.json")
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Empty(t, res.stdout)
	assert.FileExists(t, filepath.Join(dir, "st", "history.db"))
	assert.NoFileExists(t, filepath.Join(dir, "report.sarif"))
	data, err := os.ReadFile(filepath.Join(dir, "out", "trends.json"))
	require.NoError(t, err)
	assert.Contains(t, string(data), `"stable_threshold": 12.5`)
}

func TestTrendsCLI_BadFlags(t *testing.T) {
	dir := t.TempDir()
	for arg, want := range map[string]string{
		"--last=0":              "--last must be 1 or more",
		"--format=sarif":        "console, json, html",
		"--storage-backend=xml": `invalid --storage-backend value "xml"`,
	} {
		res := runTrends(t, dir, arg)
		assert.Equal(t, 3, res.exitCode, arg)
		assert.Contains(t, res.stderr, want)
	}
}

func TestAnalyzeCLI_HTMLTrendsUseTheSettings(t *testing.T) {
	dir := fixtureRepo(t)
	args := []string{"--storage-path=./st", "--save-report", "--enable-coverage=false"}
	require.Equal(t, 0, runCRA(t, dir, args...).exitCode)

	config := "analysis:\n  complexity_threshold: 7\n  min_coverage_threshold: 65\ncomparison:\n  stable_threshold: 1000000\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cra.yaml"), []byte(config), 0o600))
	appendTo(t, filepath.Join(dir, "large.go"), strings.Repeat("// More.\n", 1000))
	res := runCRA(t, dir, append(args, "--format=html", "--config=cra.yaml")...)
	require.Equal(t, 0, res.exitCode, res.stderr)

	assert.Contains(t, res.stdout, "Limit for one function: 7<")
	assert.Contains(t, res.stdout, "Minimum for a package: 65%<")
	assert.Contains(t, res.stdout, "→ Stable")
	assert.NotContains(t, res.stdout, "↑ Increasing")
}

// Without storage and in a partial run too, since the heatmap needs neither.
func TestAnalyzeCLI_HTMLHeatmapUsesTheComplexityLimit(t *testing.T) {
	res := runCRA(t, fixtureRepo(t), "--quick", "--format=html", "--complexity-threshold=7")
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, `"scale":{"limit":7,`)
}

// commitsRepo has five commits. The third makes the code more complex, and
// there is work in progress on top of the last.
func commitsRepo(t *testing.T) string {
	t.Helper()
	simple := "package m\n\nfunc F(a int) int {\n\treturn a\n}\n"
	complex := "package m\n\nfunc F(a int) int {\n\tif a > 1 {\n\t\treturn 2\n\t}\n\tif a > 2 {\n\t\treturn 3\n\t}\n\treturn a\n}\n"
	dir := writeProject(t, map[string]string{"go.mod": "module m\n", "a.go": simple})
	gitCLI(t, dir, "init", "-q")
	commit := func(message string) {
		gitCLI(t, dir, "add", "-A")
		gitCLI(t, dir, "commit", "-qm", message)
	}
	commit("start")
	gitCLI(t, dir, "mv", "a.go", "b.go")
	commit("rename")
	write(t, dir, "b.go", complex)
	commit("more branches")
	write(t, dir, "NOTES", "x\n")
	commit("notes")
	write(t, dir, "NOTES", "y\n")
	commit("more notes")
	write(t, dir, "b.go", "package m // not committed\n")
	return dir
}

type commitTrends struct {
	Source string `json:"source"`
	Runs   []struct {
		Subject string             `json:"subject"`
		Author  string             `json:"author"`
		Metrics map[string]float64 `json:"metrics"`
	} `json:"runs"`
	Regressions []struct {
		Subject string  `json:"subject"`
		Metric  string  `json:"metric"`
		Before  float64 `json:"before"`
		After   float64 `json:"after"`
	} `json:"regressions"`
	Notes []string `json:"notes"`
}

func TestTrendsCLI_Commits(t *testing.T) {
	dir := commitsRepo(t)
	t.Setenv("TMPDIR", t.TempDir())
	status := func() string {
		out, _ := run(t, dir, "git", "status", "--porcelain", "--branch")
		return out
	}
	before := status()

	for name, tt := range map[string]struct {
		args     []string
		subjects []string
	}{
		"all":     {[]string{"--commits=all"}, []string{"start", "rename", "more branches", "notes", "more notes"}},
		"some":    {[]string{"--commits=4"}, []string{"rename", "more branches", "notes", "more notes"}},
		"sampled": {[]string{"--commits=all", "--every=4"}, []string{"start", "more notes"}},
	} {
		t.Run(name, func(t *testing.T) {
			res := runTrends(t, dir, append(tt.args, "--format=json")...)
			require.Equal(t, 0, res.exitCode, res.stderr)
			var got commitTrends
			require.NoError(t, json.Unmarshal([]byte(res.stdout), &got), res.stdout)
			var subjects []string
			for _, r := range got.Runs {
				subjects = append(subjects, r.Subject)
				assert.Equal(t, "Test", r.Author)
			}
			assert.Equal(t, "commits", got.Source)
			assert.Equal(t, tt.subjects, subjects)
			require.Len(t, got.Regressions, 2, "complexity, and an issue about it")
			for _, r := range got.Regressions {
				assert.Equal(t, "more branches", r.Subject)
			}
			assert.Equal(t, "average_complexity", got.Regressions[0].Metric)
			assert.Equal(t, []float64{1, 3}, []float64{got.Regressions[0].Before, got.Regressions[0].After})
		})
	}

	assert.Equal(t, before, status())
	left, err := os.ReadDir(os.TempDir())
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestTrendsCLI_CommitFlags(t *testing.T) {
	dir := commitsRepo(t)
	for want, args := range map[string][]string{
		"--commits must be 1 or more, or all":              {"--commits=0"},
		"--every needs --commits":                          {"--every=10"},
		`invalid --every value "2m"`:                       {"--commits=5", "--every=2m"},
		"--last is for stored runs, not for --commits":     {"--commits=5", "--last=3"},
		"--storage-path is for stored runs, not for --com": {"--commits=5", "--storage-path=x"},
	} {
		res := runTrends(t, dir, args...)
		assert.Equal(t, 3, res.exitCode, args)
		assert.Contains(t, res.stderr, want)
	}
	res := runTrends(t, t.TempDir(), "--commits=5")
	assert.Equal(t, 3, res.exitCode)
	assert.Contains(t, res.stderr, "not a git repository")
}

func TestTrendsCLI_ShallowClone(t *testing.T) {
	clone := filepath.Join(t.TempDir(), "clone")
	gitCLI(t, commitsRepo(t), "clone", "-q", "--depth=2", "file://"+filepath.ToSlash(commitsRepo(t)), clone)
	res := runTrends(t, clone, "--commits=10")
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, "Note: this is a shallow clone, so older commits are missing")
	assert.NotContains(t, runTrends(t, clone, "--commits=1").stdout, "shallow")
}
