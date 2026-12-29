package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const twoProjectsYAML = `project: all
analysis:
  complexity_threshold: 12
  max_imports: 7
projects:
  - name: billing
    path: services/billing/
    shared: [common, ./proto]
  - path: services/worker
    language: python
    exclude_patterns: ["migrations/**"]
    analysis:
      complexity_threshold: 15
      coverage_timeout_seconds: 60
`

func TestLoad_Projects(t *testing.T) {
	loaded, errs, warnings := load(t, twoProjectsYAML)
	require.Empty(t, errs)
	assert.Empty(t, warnings)
	cfg := loaded.Config
	assert.Equal(t, "all", cfg.Project)
	require.Len(t, cfg.Projects, 2)

	billing, worker := cfg.Projects[0], cfg.Projects[1]
	assert.Equal(t, "services/billing", billing.Path)
	assert.Equal(t, []string{"common", "proto"}, billing.Shared)
	assert.Equal(t, cfg.Analysis, cfg.ProjectAnalysis(billing))

	assert.Equal(t, "services/worker", worker.Name, "the path is the default name")
	assert.Equal(t, "python", worker.Language)
	assert.Equal(t, []string{"migrations/**"}, worker.ExcludePatterns)
	settings := cfg.ProjectAnalysis(worker)
	assert.Equal(t, 15, settings.ComplexityThreshold)
	assert.Equal(t, 7, settings.MaxImports, "the other settings come from the main section")
	assert.True(t, settings.CoverageTimeoutSet)
	assert.Equal(t, 12, cfg.Analysis.ComplexityThreshold)
	assert.False(t, cfg.Analysis.CoverageTimeoutSet)
}

func TestLoad_DefaultHasNoProjects(t *testing.T) {
	loaded, errs, _ := load(t, "language: go\n")
	require.Empty(t, errs)
	assert.Empty(t, loaded.Config.Project)
	assert.Empty(t, loaded.Config.Projects)
}

func TestProjectAnalysis_Precedence(t *testing.T) {
	complexity := func(t *testing.T, cfg *Config) int { return cfg.ProjectAnalysis(cfg.Projects[1]).ComplexityThreshold }

	t.Run("environment variables rank above the file", func(t *testing.T) {
		t.Setenv("CRA_ANALYSIS_COMPLEXITY_THRESHOLD", "20")
		loaded, errs, _ := load(t, twoProjectsYAML)
		require.Empty(t, errs)
		assert.Equal(t, 20, complexity(t, loaded.Config))
	})
	t.Run("a preset in the file ranks below it", func(t *testing.T) {
		loaded, errs, _ := load(t, "preset: strict\n"+twoProjectsYAML)
		require.Empty(t, errs)
		assert.Equal(t, 15, complexity(t, loaded.Config))
		assert.Equal(t, loaded.Config.Analysis.MaxParameters, loaded.Config.ProjectAnalysis(loaded.Config.Projects[1]).MaxParameters)
	})
	t.Run("an explicit preset ranks above it", func(t *testing.T) {
		load(t, twoProjectsYAML) // writes config.yaml
		loaded, err := Load("config.yaml", "strict")
		require.NoError(t, err)
		assert.Equal(t, loaded.Config.Analysis.ComplexityThreshold, complexity(t, loaded.Config))
	})
	t.Run("flags win", func(t *testing.T) {
		loaded, errs, _ := load(t, twoProjectsYAML)
		require.Empty(t, errs)
		loaded.Config.Merge(map[string]interface{}{
			"complexity_threshold": 3, "language": "go", "exclude": []string{"gen/**"}, "workers": 2, "diff_mode": "staged", "project": "billing",
		})
		assert.Equal(t, 3, complexity(t, loaded.Config))
		assert.Equal(t, "billing", loaded.Config.Project)
		assert.Empty(t, loaded.Config.Projects[1].Language)
		settings := loaded.Config.ProjectAnalysis(loaded.Config.Projects[1])
		assert.Contains(t, settings.ExcludePatterns, "gen/**")
		assert.Equal(t, 2, settings.Workers)
		assert.Equal(t, "staged", settings.Diff.Mode)
	})
}

func TestLoad_InvalidProjects(t *testing.T) {
	tests := []struct {
		name, yaml string
		want       []string
	}{
		{"not a list", "projects: all\n", []string{`config.yaml:1: projects: expected a list of projects, got "all"`}},
		{"no path", "projects:\n  - name: a\n", []string{`config.yaml:2: projects[0].path: required`}},
		{"absolute path", "projects:\n  - path: /srv\n", []string{`config.yaml:2: projects[0].path: "/srv" must be a path below the analyzed directory`}},
		{"path outside", "projects:\n  - path: a\n    shared: [../lib]\n", []string{`config.yaml:3: projects[0].shared: "../lib" must be a path below the analyzed directory`}},
		{"same name", "projects:\n  - path: a\n  - name: a\n    path: b\n", []string{`config.yaml:3: projects[1].name: "a" is already the name of another project`}},
		{"same path", "projects:\n  - path: a\n  - name: b\n    path: ./a\n", []string{`config.yaml:4: projects[1].path: "./a" is already the path of another project`}},
		{"reserved name", "projects:\n  - path: all\n", []string{`config.yaml:2: projects[0].name: "all" stands for every project; choose another name`}},
		{"language", "projects:\n  - path: a\n    language: ruby\n", []string{`config.yaml:3: projects[0].language: unknown value "ruby" (valid: auto, all, go, python, javascript, kotlin, java)`}},
		{"analysis value", "projects:\n  - path: a\n    analysis:\n      max_imports: -1\n", []string{`config.yaml:4: projects[0].analysis.max_imports: must be 0 or more, got -1`}},
		{"excludes under analysis", "projects:\n  - path: a\n    analysis:\n      exclude_patterns: [b]\n", []string{`config.yaml:4: projects[0].analysis.exclude_patterns: set the project's own exclude_patterns instead`}},
		{"workers", "projects:\n  - path: a\n    analysis:\n      workers: 2\n", []string{`config.yaml:4: projects[0].analysis.workers: applies to the whole run; set it in the main analysis section`}},
		{"glob", "projects:\n  - path: a\n    exclude_patterns: ['[a']\n", []string{`config.yaml:3: projects[0].exclude_patterns: "[a" is not a valid glob pattern`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs, _ := load(t, tt.yaml)
			assert.Equal(t, tt.want, errs)
		})
	}
}

func TestLoad_ProjectWarnings(t *testing.T) {
	_, errs, warnings := load(t, "projects:\n  - path: a\n    langauge: go\n    analysis:\n      max_import: 3\n      max_parameters: 90\n")
	assert.Empty(t, errs)
	assert.Equal(t, []string{
		`config.yaml:3: projects[0].langauge: unknown setting, ignored (did you mean language?)`,
		`config.yaml:5: projects[0].analysis.max_import: unknown setting, ignored (did you mean max_imports?)`,
		`config.yaml:6: projects[0].analysis.max_parameters: 90 is unusual (typical: 0 to 20)`,
	}, warnings)
}

func TestYAML_ProjectsLoadBack(t *testing.T) {
	loaded, errs, _ := load(t, twoProjectsYAML)
	require.Empty(t, errs)
	data, err := loaded.Config.YAML()
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(data, &map[string]any{}))

	again, errs, warnings := load(t, string(data))
	require.Empty(t, errs)
	assert.Empty(t, warnings)
	assert.Equal(t, loaded.Config.Projects, again.Config.Projects)
}
