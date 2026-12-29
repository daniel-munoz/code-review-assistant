package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIncludeBlame(t *testing.T) {
	assert.False(t, Default().Analysis.IncludeBlame, "opt-in")

	cfg, err := LoadConfig(writeConfig(t, t.TempDir(), "analysis:\n  include_blame: true\n"))
	require.NoError(t, err)
	assert.True(t, cfg.Analysis.IncludeBlame)
	cfg.Merge(map[string]interface{}{"include_blame": false})
	assert.False(t, cfg.Analysis.IncludeBlame)

	_, err = LoadConfig(writeConfig(t, t.TempDir(), "projects:\n  - path: a\n    analysis:\n      include_blame: true\n"))
	assert.ErrorContains(t, err, "applies to the whole run")
}
