package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pythonDepsRepo is a git repository with the Python dependency fixture.
func pythonDepsRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.CopyFS(dir, os.DirFS(filepath.Join("testdata", "python-deps"))))
	gitCLI(t, dir, "init", "-q")
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

type pythonDepsReport struct {
	Result struct {
		Dependencies struct {
			Packages []struct {
				PackageName     string   `json:"package_name"`
				ExternalImports []string `json:"external_imports"`
			} `json:"packages"`
			CircularDependencies []struct {
				Cycle []string `json:"cycle"`
			} `json:"circular_dependencies"`
			DeclaredDependencies []string `json:"declared_dependencies"`
		} `json:"dependencies"`
		Issues []struct {
			Type, Message string
		} `json:"issues"`
	} `json:"result"`
}

func TestPythonDepsCLI_JSON(t *testing.T) {
	dir := pythonDepsRepo(t)
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(cfg, []byte("analysis:\n  max_external_dependencies: 1\n"), 0o644))

	res := runCRA(t, dir, "--config", cfg, "--enable-coverage=false", "-f", "json", "--fail-on=error")
	assert.Equal(t, 2, res.exitCode, "a circular import is an error: %s", res.stderr)

	var report pythonDepsReport
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &report), res.stdout)
	deps := report.Result.Dependencies
	assert.Len(t, deps.Packages, 4)
	assert.Len(t, deps.CircularDependencies, 1)
	assert.Equal(t, []string{"google-cloud-storage", "pytest", "pyyaml", "requests"}, deps.DeclaredDependencies)

	var flagged []string
	for _, issue := range report.Result.Issues {
		if issue.Type == "too_many_external_deps" {
			flagged = append(flagged, issue.Message)
		}
	}
	assert.Equal(t, []string{"Package shop.report has too many external dependencies"}, flagged)
}

func TestPythonDepsCLI_AllFormats(t *testing.T) {
	dir := pythonDepsRepo(t)
	for _, format := range []string{"console", "markdown", "html"} {
		t.Run(format, func(t *testing.T) {
			res := runCRA(t, dir, "--enable-coverage=false", "-v", "-f", format)
			require.Zero(t, res.exitCode, res.stderr)
			for _, want := range []string{"Circular Dependencies", "shop.catalog", "shop.orders", "google-cloud-storage"} {
				assert.Contains(t, res.stdout, want)
			}
		})
	}
}

func TestPythonDepsCLI_DiffWithDeps(t *testing.T) {
	dir := pythonDepsRepo(t)
	appendTo(t, filepath.Join(dir, "src", "shop", "report.py"), "\n# changed\n")
	gitCLI(t, dir, "add", "-A")

	res := runCRA(t, dir, "--staged", "--with-deps", "-f", "json")
	require.Zero(t, res.exitCode, res.stderr)
	var report pythonDepsReport
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &report), res.stdout)
	assert.Len(t, report.Result.Dependencies.CircularDependencies, 1, "the whole project is checked")
	assert.Contains(t, report.Result.Dependencies.DeclaredDependencies, "pyyaml")
}
