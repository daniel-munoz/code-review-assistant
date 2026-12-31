package orchestrator

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
)

// newRepo commits the given files, by path, to a new repository.
func newRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	for rel, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	gitT(t, dir, "init", "-q")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

func messages(r *analyzer.AnalysisResult, kind string) []string {
	found := []string{}
	for _, issue := range r.Issues {
		if issue.Type == kind {
			found = append(found, issue.Message)
		}
	}
	return found
}

// Each project has a package "big" with more imports than allowed, external ones
// included, and a package "small" without any.
func TestRunDiff_ImportIssuesAreOnlyAboutChangedPackages(t *testing.T) {
	tests := map[string]struct {
		files      map[string]string
		big, small string // Files to change
		name       string // Of the big package in messages
		comment    string
	}{
		"go": {
			files: map[string]string{
				"go.mod":         "module example.com/m\n\ngo 1.22\n",
				"big/big.go":     "package big\n\nimport (\n\t_ \"example.org/x\"\n\t_ \"example.org/y\"\n)\n",
				"small/small.go": "package small\n",
			},
			big: "big/big.go", small: "small/small.go", name: "big", comment: "// changed\n",
		},
		"python": {
			files: map[string]string{
				"requirements.txt":  "requests\nflask\n",
				"app/__init__.py":   "",
				"app/big.py":        "import requests\nimport flask\n",
				"app/small.py":      "X = 1\n",
				"other/__init__.py": "",
			},
			big: "app/big.py", small: "app/small.py", name: "app.big", comment: "# changed\n",
		},
		"javascript": {
			files: map[string]string{
				"package.json":  `{"name":"demo","version":"1.0.0"}`,
				"big/big.js":    "import 'react';\nimport 'lodash';\n",
				"small/util.js": "export const x = 1;\n",
			},
			big: "big/big.js", small: "small/util.js", name: "big", comment: "// changed\n",
		},
		"kotlin": {
			files: map[string]string{
				"build.gradle.kts":            "plugins { kotlin(\"jvm\") version \"2.0.0\" }\n",
				"src/main/kotlin/big/Big.kt":  "package big\n\nimport com.example.X\nimport org.example.Y\n\nclass Big\n",
				"src/main/kotlin/small/Sm.kt": "package small\n\nclass Small\n",
			},
			big: "src/main/kotlin/big/Big.kt", small: "src/main/kotlin/small/Sm.kt", name: "big", comment: "// changed\n",
		},
	}
	for lang, tt := range tests {
		for _, changedLines := range []bool{false, true} {
			name := lang
			if changedLines {
				name += " with changed lines"
			}
			t.Run(name, func(t *testing.T) {
				dir := newRepo(t, tt.files)
				run := func() *analyzer.AnalysisResult {
					return runDiffJSON(t, dir, config.DiffConfig{Mode: "since", Ref: "HEAD", WithDeps: true, ChangedLines: changedLines}, func(c *config.Config) {
						c.Language = lang
						c.Analysis.MaxImports = 1
						c.Analysis.MaxExternalDependencies = 1
					}).result
				}
				change := func(rel string) {
					f, err := os.OpenFile(filepath.Join(dir, filepath.FromSlash(rel)), os.O_APPEND|os.O_WRONLY, 0o644)
					require.NoError(t, err)
					_, err = f.WriteString(tt.comment)
					require.NoError(t, err)
					require.NoError(t, f.Close())
				}

				change(tt.small)
				result := run()
				assert.Empty(t, messages(result, "too_many_imports"))
				assert.Empty(t, messages(result, "too_many_external_deps"))
				require.NotNil(t, result.Dependencies)
				assert.Equal(t, 1, result.Dependencies.HighImportCount, "the report is still about the whole project")

				change(tt.big)
				result = run()
				assert.Equal(t, []string{"Package " + tt.name + " has too many imports"}, messages(result, "too_many_imports"))
				assert.Equal(t, []string{"Package " + tt.name + " has too many external dependencies"}, messages(result, "too_many_external_deps"))
			})
		}
	}
}

func TestRunDiff_CircularDependenciesAreAboutTheWholeProject(t *testing.T) {
	dir := newRepo(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"a/a.go": "package a\n\nimport _ \"example.com/m/b\"\n",
		"b/b.go": "package b\n\nimport _ \"example.com/m/a\"\n",
		"c/c.go": "package c\n",
	})
	touch(t, dir, "c/c.go")
	run := runDiffJSON(t, dir, config.DiffConfig{Mode: "since", Ref: "HEAD", WithDeps: true, ChangedLines: true}, nil)
	assert.Len(t, messages(run.result, "circular_dependency"), 1)
}

func TestRunDiff_LowCoverageIsOnlyAboutChangedPackages(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test")
	}
	const code, test = "\n\nfunc F() int {\n\treturn 1\n}\n", "\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {}\n"
	dir := newRepo(t, map[string]string{
		"go.mod":      "module example.com/m\n\ngo 1.22\n",
		"a/a.go":      "package a" + code,
		"a/a_test.go": "package a" + test,
		"b/b.go":      "package b" + code,
		"b/b_test.go": "package b" + test,
	})
	touch(t, dir, "a/a.go")
	for _, changedLines := range []bool{false, true} {
		run := runDiffJSON(t, dir, config.DiffConfig{Mode: "since", Ref: "HEAD", WithCoverage: true, ChangedLines: changedLines}, nil)
		assert.Equal(t, []string{"Package example.com/m/a has low test coverage"}, messages(run.result, "low_coverage"))
		require.NotNil(t, run.result.Coverage)
		assert.Len(t, run.result.Coverage.Packages, 2, "the report is still about the whole project")
		assert.Equal(t, 2, run.result.Coverage.LowCoverageCount)
	}
}
