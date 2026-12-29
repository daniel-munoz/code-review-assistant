package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/formula"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const metricsYAML = `custom_metrics:
  - name: untested_complexity
    description: Complexity that no test runs
    formula: sum(complexity) * (100 - coverage) / 100
    threshold: 30
    severity: warning
  - name: package_maintainability
    description: Average index
    formula: maintainability
    level: package
    threshold: 0.5
    flag_when: below
    severity: info
    enabled: false
`

func TestLoad_CustomMetrics(t *testing.T) {
	loaded, errs, warnings := load(t, metricsYAML)
	require.Empty(t, errs)
	assert.Empty(t, warnings)

	thirty, half, off := 30.0, 0.5, false
	metrics := loaded.Config.CustomMetrics
	assert.Equal(t, []CustomMetric{
		{Name: "untested_complexity", Description: "Complexity that no test runs", Formula: "sum(complexity) * (100 - coverage) / 100", Threshold: &thirty, Severity: "warning"},
		{Name: "package_maintainability", Description: "Average index", Formula: "maintainability", Level: "package", Threshold: &half, FlagWhen: "below", Severity: "info", Enabled: &off},
	}, metrics)
	assert.Equal(t, formula.File, metrics[0].LevelOrDefault())
	assert.Equal(t, formula.Package, metrics[1].LevelOrDefault())
	assert.False(t, metrics[0].FlagsBelow())
	assert.True(t, metrics[1].FlagsBelow())
	assert.True(t, metrics[0].IsEnabled())
	assert.False(t, metrics[1].IsEnabled())
}

func TestLoad_InvalidCustomMetrics(t *testing.T) {
	metric := func(formula, extra string) string {
		return "custom_metrics:\n  - name: a_metric\n    description: D\n    formula: " + formula + "\n" + extra
	}
	tests := []struct {
		name, yaml string
		want       []string
	}{
		{"not a list", "custom_metrics: 5\n", []string{`config.yaml:1: custom_metrics: expected a list of metrics, got 5`}},
		{"section", "custom_metrics:\n  name: a\n", []string{`config.yaml:1: custom_metrics: expected a list of metrics, got a section`}},
		{"item is text", "custom_metrics:\n  - loc\n", []string{`config.yaml:2: custom_metrics[0]: expected a section, got "loc"`}},
		{"nothing set", "custom_metrics:\n  - enabled: true\n", []string{
			`config.yaml:2: custom_metrics[0].name: required`,
			`config.yaml:2: custom_metrics[0].description: required`,
			`config.yaml:2: custom_metrics[0].formula: required`,
		}},
		{"unknown name", metric("covrage * 2", ""), []string{`config.yaml:4: custom_metrics[0].formula: unknown name "covrage" (did you mean coverage?)`}},
		{"upper case", metric("avg(Complexity)", ""), []string{`config.yaml:4: custom_metrics[0].formula: unknown name "Complexity" (did you mean complexity?)`}},
		{"nothing like it", metric("banana", ""), []string{`config.yaml:4: custom_metrics[0].formula: unknown name "banana"`}},
		{"no aggregation", metric("complexity", ""), []string{
			`config.yaml:4: custom_metrics[0].formula: complexity is a number per function; use avg(complexity), max(complexity) or sum(complexity)`}},
		{"level matters", metric("commits", "    level: project\n"), []string{
			`config.yaml:4: custom_metrics[0].formula: commits is a number per file; use avg(commits), max(commits) or sum(commits)`}},
		{"level", metric("loc", "    level: function\n"), []string{`config.yaml:5: custom_metrics[0].level: unknown value "function" (valid: file, package, project)`}},
		{"threshold", metric("loc", "    threshold: high\n    severity: info\n"), []string{`config.yaml:5: custom_metrics[0].threshold: expected a number, got "high"`}},
		{"infinite threshold", metric("loc", "    threshold: .inf\n    severity: info\n"), []string{`config.yaml:5: custom_metrics[0].threshold: expected a number, got +Inf`}},
		{"threshold without severity", metric("loc", "    threshold: 3\n"), []string{`config.yaml:2: custom_metrics[0].severity: required with a threshold`}},
		{"severity", metric("loc", "    threshold: 3\n    severity: fatal\n"), []string{`config.yaml:6: custom_metrics[0].severity: unknown value "fatal" (valid: info, warning, error)`}},
		{"flag_when", metric("loc", "    threshold: 3\n    severity: info\n    flag_when: under\n"), []string{`config.yaml:7: custom_metrics[0].flag_when: unknown value "under" (valid: above, below)`}},
		{"enabled", metric("loc", "    enabled: maybe\n"), []string{`config.yaml:5: custom_metrics[0].enabled: expected true or false, got "maybe"`}},
		{"disabled ones are checked too", metric("1 +", "    enabled: false\n"), []string{`config.yaml:4: custom_metrics[0].formula: ends too early`}},
		{"built-in name", strings.Replace(metric("loc", ""), "a_metric", "hotspot", 1), []string{`config.yaml:2: custom_metrics[0].name: "hotspot" is a built-in issue type`}},
		{"name form", strings.Replace(metric("loc", ""), "a_metric", "Risk", 1), []string{`config.yaml:2: custom_metrics[0].name: "Risk" must be snake_case, like risk_score`}},
		{"same name twice", metric("loc", "  - name: a_metric\n    description: D\n    formula: loc\n"), []string{`config.yaml:5: custom_metrics[1].name: "a_metric" is already the name of another metric`}},
		{"name of a rule", ruleYAML(strings.Replace(metric("loc", ""), "a_metric", "a_rule", 1)), []string{`config.yaml:8: custom_metrics[0].name: "a_rule" is already the name of another rule`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs, warnings := load(t, tt.yaml)
			assert.Equal(t, tt.want, errs)
			assert.Empty(t, warnings)
		})
	}
}

func TestLoad_CustomMetricWarnings(t *testing.T) {
	_, errs, warnings := load(t, "custom_metrics:\n  - name: a\n    description: D\n    formula: loc\n    flag_when: below\n    severity: info\n    treshold: 3\n")
	assert.Empty(t, errs)
	assert.Equal(t, []string{
		"config.yaml:7: custom_metrics[0].treshold: unknown setting, ignored (did you mean threshold?)",
		"config.yaml:6: custom_metrics[0].severity: has no effect without a threshold",
		"config.yaml:5: custom_metrics[0].flag_when: has no effect without a threshold",
	}, warnings)
}

func TestLoad_CustomMetricsCannotComeFromEnv(t *testing.T) {
	t.Setenv("CRA_CUSTOM_METRICS", "loc")
	_, errs, _ := load(t, "")
	assert.Equal(t, []string{`CRA_CUSTOM_METRICS: expected a list of metrics, got "loc"`}, errs)
}

func TestConfigYAML_KeepsCustomMetrics(t *testing.T) {
	loaded, _, _ := load(t, metricsYAML)
	out, err := loaded.Config.YAML()
	require.NoError(t, err)
	again, errs, warnings := load(t, string(out))
	assert.Empty(t, errs)
	assert.Empty(t, warnings)
	assert.Equal(t, loaded.Config, again.Config)
}

func TestDocs_CustomMetricExamplesAreValid(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	require.NoError(t, err)
	_, section, ok := strings.Cut(string(readme), "\n## Custom Metrics\n")
	require.True(t, ok)
	section, _, _ = strings.Cut(section, "\n## ")
	examples, err := os.ReadFile(filepath.Join("..", "..", "examples", "custom-metrics.yaml"))
	require.NoError(t, err)

	for _, name := range formula.Names() {
		assert.Contains(t, section, "`"+name+"`")
	}
	count := 0
	for _, example := range append(yamlBlocks(section), string(examples)) {
		loaded, errs, warnings := load(t, example)
		assert.Empty(t, errs)
		assert.Empty(t, warnings)
		count += len(loaded.Config.CustomMetrics)
	}
	assert.Equal(t, 8, count)
}
