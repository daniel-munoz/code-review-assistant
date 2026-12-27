package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadConfig_NestedEnvOverridesDefaults(t *testing.T) {
	t.Setenv("CRA_PRESET", "")
	t.Setenv("CRA_ANALYSIS_COMPLEXITY_THRESHOLD", "17")
	t.Setenv("CRA_ANALYSIS_MIN_COMMENT_RATIO", "0.4")
	t.Setenv("CRA_ANALYSIS_ENABLE_COVERAGE", "false")
	t.Setenv("CRA_ANALYSIS_EXCLUDE_PATTERNS", "gen/**,*.pb.go")
	t.Setenv("CRA_OUTPUT_FORMAT", "json")
	t.Setenv("CRA_STORAGE_PROJECT_MODE", "true")
	t.Setenv("CRA_COMPARISON_STABLE_THRESHOLD", "2.5")

	cfg, err := LoadConfig(writeConfig(t, t.TempDir(), ""))
	require.NoError(t, err)

	want := Default()
	want.Analysis.ComplexityThreshold = 17
	want.Analysis.MinCommentRatio = 0.4
	want.Analysis.EnableCoverage = false
	want.Analysis.ExcludePatterns = []string{"gen/**", "*.pb.go"}
	want.Output.Format = "json"
	want.Storage.ProjectMode = true
	want.Comparison.StableThreshold = 2.5
	assert.Equal(t, want, cfg)
}

func TestLoadConfig_NestedEnvBeatsConfigFile(t *testing.T) {
	t.Setenv("CRA_PRESET", "")
	t.Setenv("CRA_ANALYSIS_COMPLEXITY_THRESHOLD", "17")
	path := writeConfig(t, t.TempDir(), "analysis:\n  complexity_threshold: 12\n  max_parameters: 9\n")

	cfg, err := LoadConfig(path)
	require.NoError(t, err)

	assert.Equal(t, 17, cfg.Analysis.ComplexityThreshold)
	assert.Equal(t, 9, cfg.Analysis.MaxParameters, "keys without an env var keep the file's value")
}

func TestLoadConfig_EmptyNestedEnvIsIgnored(t *testing.T) {
	t.Setenv("CRA_PRESET", "")
	t.Setenv("CRA_ANALYSIS_COMPLEXITY_THRESHOLD", "")
	path := writeConfig(t, t.TempDir(), "analysis:\n  complexity_threshold: 12\n")

	cfg, err := LoadConfig(path)
	require.NoError(t, err)
	assert.Equal(t, 12, cfg.Analysis.ComplexityThreshold)
}

// The README documents that env ranks above a config file's preset but below
// an explicit one.
func TestLoadConfigWithPreset_NestedEnvPrecedence(t *testing.T) {
	t.Setenv("CRA_PRESET", "")
	t.Setenv("CRA_ANALYSIS_COMPLEXITY_THRESHOLD", "17")
	path := writeConfig(t, t.TempDir(), "preset: strict\n")

	fromFile, err := LoadConfigWithPreset(path, "")
	require.NoError(t, err)
	want := presetAnalysis(t, "strict")
	want.ComplexityThreshold = 17
	assert.Equal(t, want, fromFile.Analysis)

	explicit, err := LoadConfigWithPreset(path, "strict")
	require.NoError(t, err)
	assert.Equal(t, presetAnalysis(t, "strict"), explicit.Analysis)
}
