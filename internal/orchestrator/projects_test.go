package orchestrator

import (
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const manyParams = "(a, b, c, d, e, f int) int {\n\treturn a\n}\n"

// newMonorepo creates a repository with two Go services, a Python one, a web
// app, a shared directory and a loose script.
func newMonorepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"services/api/go.mod":              "module example.com/api\n\ngo 1.24\n",
		"services/api/main.go":             "package main\n\nimport \"example.com/api/store\"\n\nfunc main() { store.Open() }\n",
		"services/api/store/store.go":      "package store\n\n// Open does nothing.\nfunc Open() {}\n",
		"services/billing/go.mod":          "module example.com/billing\n\ngo 1.24\n",
		"services/billing/main.go":         "package main\n\nfunc main() {}\n\nfunc bill" + manyParams,
		"services/worker/requirements.txt": "flask\n",
		"services/worker/app.py":           "import flask\n\n\ndef run():\n    return flask\n",
		"web/package.json":                 "{}",
		"web/index.js":                     "export function f() { return 1 }\n",
		"common/util.go":                   "package common\n\nfunc shared" + manyParams,
		"release.py":                       "print(1)\n",
		"README.md":                        "# repo\n",
	})
	return dir
}

func project(name string, more ...func(*config.Config)) func(*config.Config) {
	return func(cfg *config.Config) {
		cfg.Project = name
		cfg.Language = "auto"
		cfg.Analysis.EnableCoverage = false
		for _, change := range more {
			change(cfg)
		}
	}
}

func withProjects(projects ...config.ProjectConfig) func(*config.Config) {
	return func(cfg *config.Config) { cfg.Projects = projects }
}

func projectNames(r *analyzer.AnalysisResult) []string {
	names := []string{}
	for _, p := range r.Projects {
		names = append(names, p.Name)
	}
	return names
}

// filesByProject returns the paths relative to dir. A shared file is under each
// of its projects.
func filesByProject(t *testing.T, dir string, r *analyzer.AnalysisResult) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, f := range r.Files {
		rel, err := filepath.Rel(dir, f.Path)
		require.NoError(t, err)
		for _, name := range f.Projects {
			out[name] = append(out[name], filepath.ToSlash(rel))
		}
	}
	return out
}

func issuesOfType(r *analyzer.AnalysisResult, kind string) [][]string {
	var projects [][]string
	for _, issue := range r.Issues {
		if issue.Type == kind {
			projects = append(projects, issue.Projects)
		}
	}
	return projects
}

func TestRunProjects_AnalyzesEachProject(t *testing.T) {
	dir := newMonorepo(t)
	run := runDiffJSON(t, dir, config.DiffConfig{}, project("all"))
	r := run.result

	assert.Equal(t, map[string][]string{
		"services/api":     {"services/api/main.go", "services/api/store/store.go"},
		"services/billing": {"services/billing/main.go"},
		"services/worker":  {"services/worker/app.py"},
		"web":              {"web/index.js"},
	}, filesByProject(t, dir, r))
	assert.Equal(t, []string{"services/api", "services/billing", "services/worker", "web"}, projectNames(r))
	assert.Equal(t, []string{"go", "javascript", "python"}, languageNames(r))
	assert.Equal(t, dir, r.ProjectPath)
	assert.Equal(t, 5, r.TotalFiles)
	assert.Equal(t, [][]string{{"services/billing"}}, issuesOfType(r, "too_many_parameters"))
	assert.Equal(t, "Note: 2 source files are in no project and were left out\n", run.stderr)
}

func TestRunProjects_DependenciesAreOfEachProject(t *testing.T) {
	r := runDiffJSON(t, newMonorepo(t), config.DiffConfig{}, project("all")).result

	internal := map[string][]string{}
	for _, p := range r.Dependencies.Packages {
		internal[p.Project] = append(internal[p.Project], p.InternalImports...)
	}
	assert.Equal(t, []string{"example.com/api/store"}, internal["services/api"], "its go.mod tells own packages from others")
	assert.Equal(t, []string{"flask"}, r.Dependencies.DeclaredDependencies)
}

func TestRunProjects_SharedDirectories(t *testing.T) {
	dir := newMonorepo(t)
	run := runDiffJSON(t, dir, config.DiffConfig{}, project("all", withProjects(
		config.ProjectConfig{Name: "api", Path: "services/api", Shared: []string{"common"}},
		config.ProjectConfig{Name: "billing", Path: "services/billing", Shared: []string{"common"}},
	)))
	r := run.result

	assert.Equal(t, []string{"common/util.go", "services/billing/main.go"}, filesByProject(t, dir, r)["billing"])
	assert.Equal(t, 4, r.TotalFiles, "the shared file counts once")
	assert.ElementsMatch(t, [][]string{{"api", "billing"}, {"billing"}}, issuesOfType(r, "too_many_parameters"))
	for _, p := range r.Dependencies.Packages {
		assert.NotContains(t, p.PackageName, "common", "shared files have no package in a project")
	}
	assert.Contains(t, run.stderr, "3 source files are in no project", "listing projects turns detection off")
}

func TestRunProjects_OwnSettings(t *testing.T) {
	dir := newMonorepo(t)
	writeFiles(t, dir, map[string]string{
		"services/billing/gen/x.go": "package gen\n\nfunc x" + manyParams,
		"config.yaml": `
project: all
analysis:
  enable_coverage: false
projects:
  - name: api
    path: services/api
    shared: [common]
    analysis:
      max_parameters: 9
  - name: billing
    path: services/billing
    shared: [common]
    exclude_patterns: ["gen/**"]
`})
	loaded, err := config.Load(filepath.Join(dir, "config.yaml"), "")
	require.NoError(t, err)

	r := runDiffJSON(t, dir, config.DiffConfig{}, func(cfg *config.Config) {
		out := cfg.Output
		*cfg = *loaded.Config
		cfg.Output = out
	}).result

	assert.Equal(t, [][]string{{"billing"}, {"billing"}}, issuesOfType(r, "too_many_parameters"), "api allows more, also in the shared file")
	assert.NotContains(t, filesByProject(t, dir, r)["billing"], "services/billing/gen/x.go")
}

func TestRunProjects_ExcludesAreRelativeToTheRoot(t *testing.T) {
	dir := newMonorepo(t)
	r := runDiffJSON(t, dir, config.DiffConfig{}, project("all", func(cfg *config.Config) {
		cfg.Analysis.ExcludePatterns = append(cfg.Analysis.ExcludePatterns, "services/*/store/**", "web/**")
	})).result

	assert.Equal(t, []string{"services/api/main.go"}, filesByProject(t, dir, r)["services/api"])
	assert.NotContains(t, projectNames(r), "web")
}

func TestRunProjects_NestedProjectOwnsItsFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module a\n", "main.go": "package main\n\nfunc main() {}\n",
		"tools/go.mod": "module b\n", "tools/gen.go": "package main\n\nfunc main() {}\n",
	})
	r := runDiffJSON(t, dir, config.DiffConfig{}, project("all")).result

	assert.Equal(t, map[string][]string{".": {"main.go"}, "tools": {"tools/gen.go"}}, filesByProject(t, dir, r))
}

func TestRunProjects_AllLanguages(t *testing.T) {
	dir := newMonorepo(t)
	writeFiles(t, dir, map[string]string{"services/api/gen.py": "def f():\n    return 1\n"})
	r := runDiffJSON(t, dir, config.DiffConfig{}, project("all", func(cfg *config.Config) { cfg.Language = "all" })).result

	assert.Equal(t, []string{"go", "python"}, r.Projects[0].Languages)
	assert.Contains(t, filesByProject(t, dir, r)["services/api"], "services/api/gen.py")
}

func TestRunProjects_NotesOtherLanguages(t *testing.T) {
	dir := newMonorepo(t)
	writeFiles(t, dir, map[string]string{"services/api/package.json": "{}"})
	run := runDiffJSON(t, dir, config.DiffConfig{}, project("all"))
	assert.Contains(t, run.stderr, "Note: analyzing only Go in services/api, but it also has JavaScript/TypeScript; use --language all to analyze every language\n")
}

func TestRunProjects_Single(t *testing.T) {
	dir := newMonorepo(t)
	run := runDiffJSON(t, dir, config.DiffConfig{}, project("services/billing"))
	r := run.result

	assert.Nil(t, r.Projects, "a normal report")
	assert.Nil(t, r.Languages)
	assert.Equal(t, filepath.Join(dir, "services", "billing"), r.ProjectPath)
	require.Len(t, r.Files, 1)
	assert.Equal(t, filepath.Join(dir, "services", "billing", "main.go"), r.Files[0].Path)
	assert.Empty(t, r.Files[0].Projects)
	assert.Empty(t, run.stderr)

	r = runDiffJSON(t, dir, config.DiffConfig{}, project("services/billing", func(cfg *config.Config) { cfg.Language = "all" })).result
	assert.Equal(t, []string{"go"}, languageNames(r))
	assert.Nil(t, r.Projects)
}

func TestNew_ProjectErrors(t *testing.T) {
	dir := newMonorepo(t)
	newWith := func(dir string, change func(*config.Config)) error {
		cfg := config.Default()
		change(cfg)
		_, err := New(cfg, dir)
		return err
	}

	assert.Equal(t, `no project named "api"; use all, or one of services/api, services/billing, services/worker, web`, problem.Line(newWith(dir, project("api"))))
	assert.ErrorContains(t, newWith(t.TempDir(), project("all")), "no projects found")
	assert.ErrorContains(t, newWith(dir, project("all", func(cfg *config.Config) { cfg.Output.DepGraphFormat = "dot" })),
		"--dep-graph-format needs a single project")
	assert.ErrorContains(t, newWith(dir, project("")), "it has 4 projects below it (services/api, services/billing, services/worker, web)")
}

func TestRun_SuggestsProjects(t *testing.T) {
	dir := newMonorepo(t)
	writeFiles(t, dir, map[string]string{"go.mod": "module root\n", "main.go": "package main\n\nfunc main() {}\n"})
	const note = "Note: this directory has 4 projects below it (services/api, services/billing, services/worker, web); use --project all to analyze each one from its own directory\n"

	assert.Equal(t, note, runDiffJSON(t, dir, config.DiffConfig{}, project("")).stderr)
	single := runDiffJSON(t, dir, config.DiffConfig{}, project("", func(cfg *config.Config) { cfg.Language = "go" }))
	assert.Empty(t, single.stderr)
	assert.Equal(t, 5, single.result.TotalFiles, "without --project the result is as before")
}

func TestRunProjects_ListedProjectWithoutFiles(t *testing.T) {
	dir := newMonorepo(t)
	run := runDiffJSON(t, dir, config.DiffConfig{}, project("all", withProjects(
		config.ProjectConfig{Name: "api", Path: "services/api"},
		config.ProjectConfig{Name: "web", Path: "web", Language: "python"},
	)))
	assert.Equal(t, []string{"api"}, projectNames(run.result))
	assert.Contains(t, run.stderr, "Note: project web has no source files to analyze\n")
}

func TestRunProjects_Diff(t *testing.T) {
	dir := newMonorepo(t)
	gitT(t, dir, "init", "-b", "main")
	gitT(t, dir, "add", ".")
	gitT(t, dir, "commit", "-m", "start")
	shared := withProjects(
		config.ProjectConfig{Name: "api", Path: "services/api", Shared: []string{"common"}},
		config.ProjectConfig{Name: "billing", Path: "services/billing", Shared: []string{"common"}},
		config.ProjectConfig{Name: "worker", Path: "services/worker"},
	)

	t.Run("nothing to analyze", func(t *testing.T) {
		r := runDiffJSON(t, dir, config.DiffConfig{Mode: "staged"}, project("all")).result
		require.NotNil(t, r.Scope)
		assert.NotNil(t, r.Projects)
		assert.Empty(t, r.Projects)
		assert.NotNil(t, r.Languages)
	})

	writeFiles(t, dir, map[string]string{
		"common/util.go":           "package common\n\nfunc shared" + manyParams + "\nfunc other" + manyParams,
		"services/worker/app.py":   "import flask\n\n\ndef run():\n    return 2\n",
		"services/billing/main.go": "package main\n\nfunc main() { println() }\n\nfunc bill" + manyParams,
		"release.py":               "print(2)\n",
	})
	gitT(t, dir, "add", ".")

	t.Run("sends each file to its projects", func(t *testing.T) {
		run := runDiffJSON(t, dir, config.DiffConfig{Mode: "staged", ChangedLines: true}, project("all", shared))
		assert.Equal(t, map[string][]string{
			"api": {"common/util.go"}, "billing": {"common/util.go", "services/billing/main.go"}, "worker": {"services/worker/app.py"},
		}, filesByProject(t, dir, run.result))
		assert.Len(t, run.result.Scope.Files, 3)
		assert.Equal(t, [][]string{{"api", "billing"}}, issuesOfType(run.result, "too_many_parameters"), "only the added function")
		assert.Greater(t, run.result.Scope.Lines.TotalIssues, run.result.Scope.Lines.Issues)
		assert.Contains(t, run.stderr, "Note: 1 changed source file is in no project and was left out\n")
	})

	t.Run("with dependencies", func(t *testing.T) {
		r := runDiffJSON(t, dir, config.DiffConfig{Mode: "staged", WithDeps: true}, project("all", shared)).result
		names := map[string]int{}
		for _, p := range r.Dependencies.Packages {
			names[p.Project]++
		}
		assert.Equal(t, map[string]int{"api": 2, "billing": 1, "worker": 1}, names, "of the whole project")
	})

	t.Run("one project", func(t *testing.T) {
		r := runDiffJSON(t, dir, config.DiffConfig{Mode: "staged"}, project("worker", shared)).result
		assert.Equal(t, []string{filepath.Join(dir, "services", "worker", "app.py")}, r.Scope.Files)
		assert.Nil(t, r.Projects)
	})
}

func TestRunProjects_History(t *testing.T) {
	dir := newMonorepo(t)
	run := func(store, name string, more ...func(*config.Config)) string {
		return runDiffJSON(t, dir, config.DiffConfig{}, project(name, append(more, func(cfg *config.Config) {
			cfg.Storage = config.StorageConfig{Enabled: true, Backend: "file", Path: store, AutoSave: true}
			cfg.Comparison = config.ComparisonConfig{Enabled: true, StableThreshold: 5}
		})...)).stderr
	}

	differ := t.TempDir()
	run(differ, "all")
	assert.Contains(t, run(differ, "all", withProjects(config.ProjectConfig{Name: "web", Path: "web"})),
		"Warning: comparing runs over different projects (services/api, services/billing, services/worker, web → web)")

	apart := t.TempDir()
	run(apart, "all")
	assert.NotContains(t, run(apart, "services/api"), "Warning", "one project has a history of its own")
}
