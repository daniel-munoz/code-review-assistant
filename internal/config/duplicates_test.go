package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDuplicateSettings(t *testing.T) {
	sizes := func(c *Config) []int { return []int{c.Analysis.DuplicateMinLines, c.Analysis.DuplicateMinTokens} }
	assert.True(t, Default().Analysis.EnableDuplicates)
	assert.Equal(t, []int{5, 50}, sizes(Default()))

	cfg, err := LoadConfig(writeConfig(t, t.TempDir(), "analysis:\n  enable_duplicates: false\n  duplicate_min_lines: 8\n  duplicate_min_tokens: 80\n"))
	require.NoError(t, err)
	assert.False(t, cfg.Analysis.EnableDuplicates)
	assert.Equal(t, []int{8, 80}, sizes(cfg))

	cfg.Merge(map[string]interface{}{"enable_duplicates": true, "duplicate_min_lines": 6, "duplicate_min_tokens": 60, "diff_with_duplicates": true})
	assert.True(t, cfg.Analysis.EnableDuplicates)
	assert.True(t, cfg.Analysis.Diff.WithDuplicates)
	assert.Equal(t, []int{6, 60}, sizes(cfg))
}

func TestDuplicateSettings_Invalid(t *testing.T) {
	for _, bad := range []string{"enable_duplicates: 3", "duplicate_min_lines: 0", "duplicate_min_tokens: -1"} {
		_, err := LoadConfig(writeConfig(t, t.TempDir(), "analysis:\n  "+bad+"\n"))
		assert.Error(t, err, bad)
	}
	for _, setting := range []string{"enable_duplicates: false", "duplicate_min_lines: 9", "duplicate_min_tokens: 90"} {
		_, err := LoadConfig(writeConfig(t, t.TempDir(), "projects:\n  - path: a\n    analysis:\n      "+setting+"\n"))
		assert.ErrorContains(t, err, "applies to the whole run", setting)
	}
}
