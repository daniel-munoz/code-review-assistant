package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSuggestions(t *testing.T) {
	assert.False(t, Default().Analysis.Suggestions, "opt-in")

	cfg, err := LoadConfig(writeConfig(t, t.TempDir(), "analysis:\n  suggestions: true\n"))
	require.NoError(t, err)
	assert.True(t, cfg.Analysis.Suggestions)
	cfg.Merge(map[string]interface{}{"suggestions": false})
	assert.False(t, cfg.Analysis.Suggestions)

	_, err = LoadConfig(writeConfig(t, t.TempDir(), "projects:\n  - path: a\n    analysis:\n      suggestions: true\n"))
	assert.ErrorContains(t, err, "applies to the whole run")
}
