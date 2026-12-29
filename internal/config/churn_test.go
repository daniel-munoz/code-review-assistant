package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefault_Churn(t *testing.T) {
	a := Default().Analysis
	assert.True(t, a.EnableChurn)
	assert.Equal(t, []int{90, 0, 300}, []int{a.ChurnDays, a.ChurnMaxCommits, a.ChurnThreshold})
	assert.Contains(t, a.ChurnExcludePatterns, "**/migrations/**")
}

func TestLoad_Churn(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, t.TempDir(), "analysis:\n  enable_churn: false\n  churn_days: 30\n  churn_max_commits: 50\n  churn_threshold: 0\n  churn_exclude_patterns: [\"db/**\"]\n"))
	require.NoError(t, err)
	a := cfg.Analysis
	assert.False(t, a.EnableChurn)
	assert.Equal(t, []int{30, 50, 0}, []int{a.ChurnDays, a.ChurnMaxCommits, a.ChurnThreshold})
	assert.Equal(t, []string{"db/**"}, a.ChurnExcludePatterns)
}

func TestMerge_Churn(t *testing.T) {
	cfg := Default()
	cfg.Merge(map[string]interface{}{"enable_churn": false, "churn_days": 0, "churn_max_commits": 20, "churn_threshold": 0})
	a := cfg.Analysis
	assert.False(t, a.EnableChurn)
	assert.Equal(t, []int{0, 20, 0}, []int{a.ChurnDays, a.ChurnMaxCommits, a.ChurnThreshold}, "0 is a choice")

	cfg = Default()
	cfg.Merge(map[string]interface{}{})
	assert.Equal(t, Default().Analysis, cfg.Analysis)
}

// Every project is measured over the same commits, but can have its own limit.
func TestLoad_ChurnPerProject(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, t.TempDir(), "projects:\n  - path: a\n    analysis:\n      churn_threshold: 500\n"))
	require.NoError(t, err)
	assert.Equal(t, 500, cfg.ProjectAnalysis(cfg.Projects[0]).ChurnThreshold)

	for _, key := range []string{"enable_churn: false", "churn_days: 30", "churn_max_commits: 5", "churn_exclude_patterns: [x]"} {
		_, err := LoadConfig(writeConfig(t, t.TempDir(), "projects:\n  - path: a\n    analysis:\n      "+key+"\n"))
		assert.ErrorContains(t, err, "applies to the whole run", key)
	}
}
