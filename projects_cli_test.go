package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeMonorepo creates a repository with two tested Go modules, one of which
// fails its tests, a Python project and a shared directory.
func writeMonorepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"services/api/go.mod":           "module example.com/api\n\ngo 1.24\n",
		"services/api/api.go":           "package api\n\nfunc One() int { return 1 }\n",
		"services/api/api_test.go":      "package api\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) { One() }\n",
		"services/broken/go.mod":        "module example.com/broken\n\ngo 1.24\n",
		"services/broken/b.go":          "package broken\n\nfunc Two(a, b, c, d, e, f int) int { return 2 }\n",
		"services/broken/b_test.go":     "package broken\n\nimport \"testing\"\n\nfunc TestTwo(t *testing.T) { t.Fatal(\"no\") }\n",
		"worker/pyproject.toml":         "[project]\nname = \"worker\"\n",
		"worker/app.py":                 "def run():\n    return 1\n",
		"libs/common/common.go":         "package common\n\nfunc F(a, b, c, d, e, f int) int { return 3 }\n",
		"node_modules/pkg/package.json": "{}",
		"node_modules/pkg/index.js":     "function f() {}\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return dir
}

type projectsReport struct {
	Result struct {
		TotalFiles int `json:"total_files"`
		Projects   []struct {
			Name     string `json:"name"`
			Coverage *struct {
				Average float64 `json:"average_coverage"`
			} `json:"coverage"`
		} `json:"projects"`
		Coverage struct {
			Packages []struct {
				Project  string  `json:"project"`
				Coverage float64 `json:"coverage"`
				Error    string  `json:"error"`
			} `json:"packages"`
		} `json:"coverage"`
	} `json:"result"`
}

func TestProjectsCLI_CoverageRunsInEachProject(t *testing.T) {
	res := runCRA(t, writeMonorepo(t), "--project", "all", "-f", "json")
	require.Zero(t, res.exitCode, res.stderr)

	var doc projectsReport
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	var names []string
	for _, p := range doc.Result.Projects {
		names = append(names, p.Name)
	}
	assert.Equal(t, []string{"services/api", "services/broken", "worker"}, names)
	assert.Equal(t, 3, doc.Result.TotalFiles)
	assert.InDelta(t, 100, doc.Result.Projects[0].Coverage.Average, 0.01)

	failed := map[string]bool{}
	for _, p := range doc.Result.Coverage.Packages {
		failed[p.Project] = p.Error != ""
	}
	assert.False(t, failed["services/api"], "the failing project doesn't take the others down")
	assert.True(t, failed["services/broken"])
	assert.Contains(t, res.stderr, "Note: 1 source file is in no project")
}

func TestProjectsCLI_SingleProjectInEveryFormat(t *testing.T) {
	dir := writeMonorepo(t)
	for _, format := range []string{"console", "markdown", "json", "html", "sarif"} {
		res := runCRA(t, dir, "--project", "services/broken", "--enable-coverage=false", "-f", format)
		require.Zero(t, res.exitCode, res.stderr)
		assert.NotContains(t, res.stdout, "app.py", format)
		if format != "console" {
			assert.Contains(t, res.stdout, "services/broken/b.go", format)
		}
		assert.NotContains(t, res.stdout, `"projects"`, format)
	}
}

func TestProjectsCLI_ConfigFileAndFailOn(t *testing.T) {
	dir := writeMonorepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(`project: all
projects:
  - name: api
    path: services/api
    shared: [libs/common]
  - path: worker
    language: python
`), 0o644))

	res := runCRA(t, dir, "--quick", "--fail-on", "warning")
	assert.Equal(t, 1, res.exitCode, "the shared file has a function with too many parameters")
	assert.Contains(t, res.stdout, "PROJECTS")
	assert.Equal(t, 0, runCRA(t, dir, "--quick", "--fail-on", "warning", "--project", "worker").exitCode, "the flag wins over the config file")
	assert.Equal(t, 0, runCRA(t, dir, "--quick", "--fail-on", "warning", "--exclude", "libs/**").exitCode)
}

func TestProjectsCLI_Errors(t *testing.T) {
	dir := writeMonorepo(t)

	res := runCRA(t, dir)
	assert.Equal(t, 3, res.exitCode)
	assert.Contains(t, res.stderr, "use analyze --project all")

	res = runCRA(t, dir, "--project", "nope")
	assert.Equal(t, 3, res.exitCode)
	assert.Contains(t, res.stderr, `no project named "nope"`)
	assert.Contains(t, res.stderr, "Fix: use all, or one of services/api, services/broken, worker\n")
	assert.Equal(t, 1, strings.Count(res.stderr, "Error:"))
}

func TestProjectsCLI_SharedFilesOfOneProject(t *testing.T) {
	dir := writeMonorepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("projects:\n  - path: services/api\n    shared: [libs/common]\n"), 0o644))

	sarif := runCRA(t, dir, "--project", "services/api", "--quick", "-f", "sarif")
	assert.Contains(t, sarif.stdout, `"uri": "libs/common/common.go"`)
	html := runCRA(t, dir, "--project", "services/api", "--quick", "-f", "html")
	assert.Contains(t, html.stdout, `"name":"libs"`, "the treemap has the path from the root")
}
