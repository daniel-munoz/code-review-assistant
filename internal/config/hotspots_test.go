package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefault_Hotspots(t *testing.T) {
	a := Default().Analysis
	assert.Equal(t, []int{50, 10}, []int{a.HotspotThreshold, a.HotspotCount})
	assert.Equal(t, []float64{1, 1}, []float64{a.HotspotChurnWeight, a.HotspotComplexityWeight})
}

func TestLoad_Hotspots(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, t.TempDir(), "analysis:\n  hotspot_threshold: 0\n  hotspot_count: 5\n  hotspot_churn_weight: 2\n  hotspot_complexity_weight: 0.5\n"))
	require.NoError(t, err)
	a := cfg.Analysis
	assert.Equal(t, []int{0, 5}, []int{a.HotspotThreshold, a.HotspotCount})
	assert.Equal(t, []float64{2, 0.5}, []float64{a.HotspotChurnWeight, a.HotspotComplexityWeight})

	for _, bad := range []string{"hotspot_threshold: 101", "hotspot_count: 0", "hotspot_churn_weight: 0", "hotspot_complexity_weight: -1"} {
		_, err := LoadConfig(writeConfig(t, t.TempDir(), "analysis:\n  "+bad+"\n"))
		assert.Error(t, err, bad)
	}
}

func TestMerge_Hotspots(t *testing.T) {
	cfg := Default()
	cfg.Merge(map[string]interface{}{"hotspot_threshold": 0, "hotspot_count": 3})
	assert.Equal(t, []int{0, 3}, []int{cfg.Analysis.HotspotThreshold, cfg.Analysis.HotspotCount}, "0 turns the threshold off")
}

func TestLoad_HotspotsPerProject(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, t.TempDir(), "projects:\n  - path: a\n    analysis:\n      hotspot_threshold: 80\n"))
	require.NoError(t, err)
	assert.Equal(t, 80, cfg.ProjectAnalysis(cfg.Projects[0]).HotspotThreshold)

	for _, key := range []string{"hotspot_count: 5", "hotspot_churn_weight: 2", "hotspot_complexity_weight: 2"} {
		_, err := LoadConfig(writeConfig(t, t.TempDir(), "projects:\n  - path: a\n    analysis:\n      "+key+"\n"))
		assert.ErrorContains(t, err, "applies to the whole run", key)
	}
}
