package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// load writes content to config.yaml and loads it, returning the errors and
// warnings as printed, with the file's directory removed.
func load(t *testing.T, content string) (loaded *Loaded, errs, warnings []string) {
	t.Helper()
	t.Setenv("CRA_PRESET", "")
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("config.yaml", []byte(content), 0o644))

	loaded, err := Load("config.yaml", "")
	var invalid *InvalidError
	if err != nil {
		require.True(t, errors.As(err, &invalid), "unexpected error: %v", err)
		for _, p := range invalid.Problems {
			errs = append(errs, p.String())
		}
	}
	for _, p := range loaded.Warnings {
		warnings = append(warnings, p.String())
	}
	return loaded, errs, warnings
}

func TestLoad_InvalidValuesAreErrors(t *testing.T) {
	tests := []struct{ name, yaml, want string }{
		{"int", "analysis:\n  max_imports: abc\n", `config.yaml:2: analysis.max_imports: expected a whole number, got "abc"`},
		{"fraction for int", "analysis:\n  max_imports: 12.7\n", `config.yaml:2: analysis.max_imports: expected a whole number, got 12.7`},
		{"float", "analysis:\n  min_comment_ratio: true\n", `config.yaml:2: analysis.min_comment_ratio: expected a number, got true`},
		{"not a number", "analysis:\n  min_comment_ratio: .nan\n", `config.yaml:2: analysis.min_comment_ratio: must be between 0 and 1, got NaN`},
		{"bool", "output:\n  verbose: \"yes\"\n", `config.yaml:2: output.verbose: expected true or false, got "yes"`},
		{"text", "output:\n  output_file: [a]\n", `config.yaml:2: output.output_file: expected text, got a list`},
		{"list", "analysis:\n  exclude_patterns:\n    a: b\n", `config.yaml:2: analysis.exclude_patterns: expected a list of text, got a section`},
		{"list items", "analysis:\n  exclude_patterns: [[a]]\n", `config.yaml:2: analysis.exclude_patterns: expected a list of text, got a list inside it`},
		{"section", "language: go\noutput: 5\n", `config.yaml:2: output: expected a section, got 5`},
		{"negative", "analysis:\n  complexity_threshold: -5\n", `config.yaml:2: analysis.complexity_threshold: must be 0 or more, got -5`},
		{"ratio as percent", "analysis:\n  min_comment_ratio: 15\n", `config.yaml:2: analysis.min_comment_ratio: must be between 0 and 1, got 15`},
		{"percent", "analysis:\n  min_coverage_threshold: 101\n", `config.yaml:2: analysis.min_coverage_threshold: must be between 0 and 100, got 101`},
		{"language", "language: ruby\n", `config.yaml:1: language: unknown value "ruby" (valid: auto, all, go, python, javascript, kotlin, java)`},
		{"format", "output:\n  format: jsn\n", `config.yaml:2: output.format: unknown value "jsn" (did you mean json? valid: console, markdown, md, json, html, sarif)`},
		{"backend", "storage:\n  backend: mysql\n", `config.yaml:2: storage.backend: unknown value "mysql" (valid: file, sqlite)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs, warnings := load(t, tt.yaml)
			assert.Equal(t, []string{tt.want}, errs)
			assert.Empty(t, warnings)
		})
	}
}

func TestLoad_ReportsEveryErrorInFileOrder(t *testing.T) {
	_, errs, warnings := load(t, "output:\n  format: jsn\nanalysis:\n  max_import: 5\n  max_imports: -1\n")
	assert.Equal(t, []string{
		`config.yaml:2: output.format: unknown value "jsn" (did you mean json? valid: console, markdown, md, json, html, sarif)`,
		`config.yaml:5: analysis.max_imports: must be 0 or more, got -1`,
	}, errs)
	assert.Len(t, warnings, 1, "warnings are kept when there are errors")
}

func TestLoad_UnknownKeysAreWarnings(t *testing.T) {
	tests := []struct{ name, yaml, want string }{
		{"typo", "analysis:\n  max_import: 5\n", `config.yaml:2: analysis.max_import: unknown setting, ignored (did you mean analysis.max_imports?)`},
		{"wrong section", "max_imports: 5\n", `config.yaml:1: max_imports: unknown setting, ignored (did you mean analysis.max_imports?)`},
		{"section typo", "anaylsis:\n  max_imports: 5\n", `config.yaml:2: anaylsis.max_imports: unknown setting, ignored (did you mean analysis.max_imports?)`},
		{"flag name", "analysis:\n  coverage_timeout: 5\n", `config.yaml:2: analysis.coverage_timeout: unknown setting, ignored (did you mean analysis.coverage_timeout_seconds?)`},
		{"nothing close", "analysis:\n  banana: 5\n", `config.yaml:2: analysis.banana: unknown setting, ignored`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loaded, errs, warnings := load(t, tt.yaml)
			assert.Empty(t, errs)
			assert.Equal(t, []string{tt.want}, warnings)
			assert.Equal(t, Default(), loaded.Config)
		})
	}
}

func TestLoad_UnusualValuesAreWarnings(t *testing.T) {
	loaded, errs, warnings := load(t, "analysis:\n  complexity_threshold: 0\n  max_parameters: 500\n")
	assert.Empty(t, errs)
	assert.Equal(t, []string{
		"config.yaml:2: analysis.complexity_threshold: 0 is unusual (typical: 2 to 50)",
		"config.yaml:3: analysis.max_parameters: 500 is unusual (typical: 0 to 20)",
	}, warnings)
	assert.Equal(t, 0, loaded.Config.Analysis.ComplexityThreshold, "the value still applies")
	assert.Equal(t, 500, loaded.Config.Analysis.MaxParameters)
}

func TestLoad_AcceptsValidFiles(t *testing.T) {
	tests := []struct{ name, yaml string }{
		{"empty", ""},
		{"null section and value", "analysis:\noutput:\n  format:\n"},
		{"quoted values", "analysis:\n  max_imports: \"12\"\n  enable_coverage: \"false\"\n  min_comment_ratio: \"0.2\"\n"},
		{"whole float", "analysis:\n  max_imports: 12.0\n  min_coverage_threshold: 60\n"},
		{"comma list", "analysis:\n  exclude_patterns: \"a/**,b/**\"\n"},
		{"upper-case keys", "Analysis:\n  Max_Imports: 12\n"},
		{"detector limits switched off", "analysis:\n  max_parameters: 0\n  max_nesting_depth: 0\n  max_return_statements: 0\n"},
		{"no minimums", "analysis:\n  min_coverage_threshold: 0\n  min_comment_ratio: 0\n  max_external_dependencies: 0\n"},
		{"all documented options", fullThresholdsYAML},
		{"preset", "preset: strict\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs, warnings := load(t, tt.yaml)
			assert.Empty(t, errs)
			assert.Empty(t, warnings)
		})
	}
}

func TestLoad_SampleConfigIsValid(t *testing.T) {
	t.Setenv("CRA_PRESET", "")
	loaded, err := Load(filepath.Join("..", "..", "config", "config.yaml"), "")
	require.NoError(t, err)
	assert.Empty(t, loaded.Warnings)
}

func TestLoad_BuiltinPresetsAreValid(t *testing.T) {
	for _, name := range builtinPresetNames {
		p, err := LoadPreset(name, "")
		require.NoError(t, err)
		assert.Empty(t, p.warnings, name)
	}
}

func TestLoad_ChecksEnvVars(t *testing.T) {
	t.Run("invalid value", func(t *testing.T) {
		t.Setenv("CRA_ANALYSIS_MAX_IMPORTS", "abc")
		t.Setenv("CRA_OUTPUT_FORMAT", "jsn")
		_, errs, _ := load(t, "")
		assert.ElementsMatch(t, []string{
			`CRA_ANALYSIS_MAX_IMPORTS: expected a whole number, got "abc"`,
			`CRA_OUTPUT_FORMAT: unknown value "jsn" (did you mean json? valid: console, markdown, md, json, html, sarif)`,
		}, errs)
	})
	t.Run("unusual value", func(t *testing.T) {
		t.Setenv("CRA_ANALYSIS_COMPLEXITY_THRESHOLD", "500")
		_, errs, warnings := load(t, "")
		assert.Empty(t, errs)
		assert.Equal(t, []string{"CRA_ANALYSIS_COMPLEXITY_THRESHOLD: 500 is unusual (typical: 2 to 50)"}, warnings)
	})
	t.Run("unknown name", func(t *testing.T) {
		t.Setenv("CRA_ANALYSIS_MAX_IMPORT", "5")
		t.Setenv("CRA_LANGUGE", "go")
		_, _, warnings := load(t, "")
		assert.ElementsMatch(t, []string{
			"CRA_ANALYSIS_MAX_IMPORT: unknown setting, ignored (did you mean CRA_ANALYSIS_MAX_IMPORTS?)",
			"CRA_LANGUGE: unknown setting, ignored (did you mean CRA_LANGUAGE?)",
		}, warnings)
	})
	t.Run("unrelated names", func(t *testing.T) {
		t.Setenv("CRA_ACTION_DIR", "/tmp/x") // set by action.yml
		t.Setenv("CRA_ANALYSIS_MAX_IMPORTS", "")
		_, errs, warnings := load(t, "")
		assert.Empty(t, errs)
		assert.Empty(t, warnings)
	})
}

func TestLoad_ChecksPresetFiles(t *testing.T) {
	t.Setenv("CRA_PRESET", "")
	dir := t.TempDir()
	cfg := writeConfig(t, dir, "")

	bad := writePresetFile(t, dir, "bad.yaml", "analysis:\n  max_imports: -1\n")
	_, err := Load(cfg, bad)
	require.Error(t, err)
	assert.Contains(t, err.Error(), bad+":2: analysis.max_imports: must be 0 or more, got -1")

	odd := writePresetFile(t, dir, "odd.yaml", "analysis:\n  complexity_threshold: 500\n")
	loaded, err := Load(cfg, odd)
	require.NoError(t, err)
	require.Len(t, loaded.Warnings, 1)
	assert.Equal(t, odd+":2: analysis.complexity_threshold: 500 is unusual (typical: 2 to 50)", loaded.Warnings[0].String())
}

func TestLoad_DeprecatedKeysShowGuidance(t *testing.T) {
	deprecatedKeys["analysis.max_deps"] = "use analysis.max_external_dependencies"
	t.Cleanup(func() { delete(deprecatedKeys, "analysis.max_deps") })
	t.Setenv("CRA_ANALYSIS_MAX_DEPS", "5")

	_, errs, warnings := load(t, "analysis:\n  max_deps: 5\n")
	assert.Empty(t, errs)
	assert.Equal(t, []string{
		"config.yaml:2: analysis.max_deps: deprecated and ignored: use analysis.max_external_dependencies",
		"CRA_ANALYSIS_MAX_DEPS: deprecated and ignored: use analysis.max_external_dependencies",
	}, warnings)
}

func TestLoad_ReportsConfigFile(t *testing.T) {
	loaded, _, _ := load(t, "")
	assert.Equal(t, "config.yaml", loaded.File)
}

func TestSettings_NumbersHaveLimits(t *testing.T) {
	for _, s := range settings {
		if s.kind == kindInt || s.kind == kindFloat {
			assert.Contains(t, numberRules, s.key)
		}
	}
	for key := range numberRules {
		assert.NotNil(t, findSetting(key), "rule for unknown setting %s", key)
	}
}

func TestConfigYAML_LoadsBackToTheSameConfig(t *testing.T) {
	loaded, _, _ := load(t, "preset: strict\nanalysis:\n  max_imports: 25\n  exclude_patterns: [\"**/*.gen.go\"]\noutput:\n  format: json\n")
	out, err := loaded.Config.YAML()
	require.NoError(t, err)

	again, errs, warnings := load(t, string(out))
	assert.Empty(t, errs)
	assert.Empty(t, warnings)
	assert.Equal(t, loaded.Config, again.Config)
}

func TestConfigYAML_OmitsEmptyPreset(t *testing.T) {
	out, err := Default().YAML()
	require.NoError(t, err)
	assert.NotContains(t, string(out), "preset")

	loaded, errs, _ := load(t, string(out))
	assert.Empty(t, errs)
	assert.Equal(t, Default(), loaded.Config)
}

// Writing the general default as a value would turn it into a chosen timeout,
// and Python would lose its longer default.
func TestConfigYAML_CommentsOutTheDefaultCoverageTimeout(t *testing.T) {
	cfg := Default()
	out, err := cfg.YAML()
	require.NoError(t, err)
	assert.Contains(t, string(out), "    # coverage_timeout_seconds: 30 (default; 300 for Python)\n")

	cfg.Merge(map[string]interface{}{"coverage_timeout": 30})
	out, err = cfg.YAML()
	require.NoError(t, err)
	assert.Contains(t, string(out), "    coverage_timeout_seconds: 30\n")
}

// readmeRow returns the generated cells of a setting's row in the README's
// table; only the description after them is written by hand.
func readmeRow(s setting) string {
	valid, typical := kindNames[s.kind], ""
	if options, ok := settingOptions[s.key]; ok {
		valid = "`" + strings.Join(options, "`, `") + "`"
	}
	if r, ok := numberRules[s.key]; ok {
		valid += fmt.Sprintf(", %v to %v", r.min, r.max)
		if r.max == noLimit {
			valid = fmt.Sprintf("%s, %v or more", kindNames[s.kind], r.min)
		}
		typical = fmt.Sprintf("%v to %v", r.low, r.high)
	}

	value := reflect.ValueOf(Default()).Elem().FieldByIndex(s.index).Interface()
	def := fmt.Sprintf("`%v`", value)
	switch v := value.(type) {
	case []string:
		def = "`" + strings.Join(v, "`, `") + "`"
	case string:
		if v == "" {
			def = "none"
		}
	}
	return fmt.Sprintf("| `%s` | %s | %s | %s |", s.key, def, valid, typical)
}

func TestREADME_ListsEverySetting(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	require.NoError(t, err)
	for _, s := range settings {
		assert.True(t, strings.Contains(string(readme), "\n"+readmeRow(s)), "README's settings table needs a row starting with:\n%s", readmeRow(s))
	}
}
