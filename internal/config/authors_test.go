package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuthorSettings(t *testing.T) {
	assert.False(t, Default().Analysis.IncludeAuthors, "opt-in")
	assert.False(t, Default().Analysis.AnonymizeAuthors)

	cfg, err := LoadConfig(writeConfig(t, t.TempDir(), "analysis:\n  include_authors: true\n  anonymize_authors: true\n"))
	require.NoError(t, err)
	assert.True(t, cfg.Analysis.IncludeAuthors)
	assert.True(t, cfg.Analysis.AnonymizeAuthors)
	cfg.Merge(map[string]interface{}{"include_authors": false, "anonymize_authors": false})
	assert.False(t, cfg.Analysis.IncludeAuthors)
	assert.False(t, cfg.Analysis.AnonymizeAuthors)

	for _, key := range []string{"include_authors", "anonymize_authors"} {
		_, err = LoadConfig(writeConfig(t, t.TempDir(), "projects:\n  - path: a\n    analysis:\n      "+key+": true\n"))
		assert.ErrorContains(t, err, key)
	}
}
