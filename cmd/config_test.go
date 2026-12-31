package cmd

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
)

// runCRA runs the CLI in a new directory holding configYAML as config.yaml
// (no file when it is empty) and returns what it printed.
func runCRA(t *testing.T, configYAML string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	t.Setenv("CRA_PRESET", "")
	t.Setenv("HOME", t.TempDir()) // no ~/.cra/config.yaml
	t.Chdir(t.TempDir())
	if configYAML != "" {
		require.NoError(t, os.WriteFile("config.yaml", []byte(configYAML), 0o644))
	}
	resetAnalyzeFlags()
	configPreset = ""
	validateRulesOptions.preset, validateRulesOptions.tree = "", false

	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	rootCmd.SetArgs(args)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
		configPreset = ""
		SetConfigFile("")
	})
	err = Execute()
	return out.String(), errOut.String(), err
}

func TestConfigValidate(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		out, errOut, err := runCRA(t, "analysis:\n  max_imports: 12\n", "config", "validate")
		require.NoError(t, err)
		assert.Regexp(t, `config\.yaml is valid\.\n$`, out)
		assert.Empty(t, errOut)
	})
	t.Run("warnings do not fail", func(t *testing.T) {
		out, errOut, err := runCRA(t, "analysis:\n  max_import: 12\n", "config", "validate")
		require.NoError(t, err)
		assert.Regexp(t, `config\.yaml is valid, with 1 warning\(s\)\.\n$`, out)
		assert.Contains(t, errOut, "Warning: ")
		assert.Contains(t, errOut, "config.yaml:2: analysis.max_import: unknown setting, ignored (did you mean analysis.max_imports?)")
	})
	t.Run("errors fail without a usage dump", func(t *testing.T) {
		out, errOut, err := runCRA(t, "analysis:\n  max_import: 12\n  max_imports: -1\n", "config", "validate")
		require.Error(t, err)
		assert.Equal(t, ExitToolError, ExitCode(err))
		assert.NotContains(t, out+errOut, "Usage:")
		assert.Contains(t, errOut, "config.yaml:3: analysis.max_imports: must be 0 or more, got -1")
		assert.Contains(t, errOut, "Warning: ", "warnings are shown next to errors")
	})
	t.Run("no config file", func(t *testing.T) {
		out, _, err := runCRA(t, "", "config", "validate")
		require.NoError(t, err)
		assert.Equal(t, "No config file found; the defaults and environment variables are valid.\n", out)
	})
	t.Run("config of an app", func(t *testing.T) {
		out, errOut, err := runCRA(t, "language: en-US\nserver:\n  port: 80\n", "config", "validate")
		require.NoError(t, err)
		assert.Equal(t, "No config file found; the defaults and environment variables are valid.\n", out)
		assert.Regexp(t, `^Note: config\.yaml was skipped.*\.cra\.yaml.*\n$`, errOut, "one line")
	})
	t.Run("missing file named by flag", func(t *testing.T) {
		_, _, err := runCRA(t, "", "config", "validate", "--config", "nope.yaml")
		require.Error(t, err)
	})
	t.Run("unknown preset", func(t *testing.T) {
		_, _, err := runCRA(t, "", "config", "validate", "--preset", "nope")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown preset")
	})
}

func TestConfigShow(t *testing.T) {
	t.Setenv("CRA_ANALYSIS_MAX_IMPORTS", "25")
	out, _, err := runCRA(t, "output:\n  format: json\n", "config", "show", "--preset", "strict")
	require.NoError(t, err)
	assert.Regexp(t, `^# Config file: .*config\.yaml\n`, out)

	// Strict sets max_imports and ranks above env, but not output.format.
	require.NoError(t, os.WriteFile("shown.yaml", []byte(out), 0o644))
	t.Setenv("CRA_ANALYSIS_MAX_IMPORTS", "")
	shown, err := config.LoadConfig("shown.yaml")
	require.NoError(t, err)
	assert.Equal(t, 7, shown.Analysis.MaxImports)
	assert.Equal(t, "json", shown.Output.Format)
	assert.Equal(t, "strict", shown.Preset)
}

func TestConfigShow_IncludesEnvAndNoFile(t *testing.T) {
	t.Setenv("CRA_ANALYSIS_MAX_IMPORTS", "25")
	out, _, err := runCRA(t, "", "config", "show")
	require.NoError(t, err)
	assert.Contains(t, out, "# Config file: none\n")
	assert.Contains(t, out, "max_imports: 25\n")
}

func TestConfig_UnknownSubcommandFails(t *testing.T) {
	_, _, err := runCRA(t, "", "config", "vaildate")
	require.Error(t, err)
}

func TestLoadAndMergeConfig_PrintsWarnings(t *testing.T) {
	resetAnalyzeFlags()
	t.Cleanup(resetAnalyzeFlags)
	useEmptyConfig(t)
	t.Setenv("CRA_ANALYSIS_MAX_IMPORT", "5")

	var errOut bytes.Buffer
	analyzeCmd.SetErr(&errOut)
	t.Cleanup(func() { analyzeCmd.SetErr(nil) })
	_, err := loadAndMergeConfig(analyzeCmd)
	require.NoError(t, err)
	assert.Equal(t, "Warning: CRA_ANALYSIS_MAX_IMPORT: unknown setting, ignored (did you mean CRA_ANALYSIS_MAX_IMPORTS?)\n", errOut.String())
}

// config can't import the language registry, so its list is checked here.
func TestConfigAcceptsEveryLanguage(t *testing.T) {
	names := language.SupportedLanguages()
	require.NotEmpty(t, names)
	for _, name := range names {
		t.Setenv("CRA_LANGUAGE", name)
		_, _, err := runCRA(t, "", "config", "validate")
		assert.NoError(t, err, name)
	}
}
