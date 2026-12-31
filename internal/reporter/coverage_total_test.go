package reporter

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
)

func TestReports_CoverageTotalIsNotAPackage(t *testing.T) {
	result := &analyzer.AnalysisResult{Metrics: &analyzer.AggregateMetrics{}, Coverage: &analyzer.CoverageReport{
		AverageCoverage: 20,
		Packages: []*analyzer.PackageCoverage{
			{PackagePath: coverage.Total, Coverage: 10}, {PackagePath: "src/a.js", Coverage: 20}},
	}}
	cfg := &config.OutputConfig{Verbose: true}

	console := captureStdout(t, func() {
		require.NoError(t, NewConsoleReporter(cfg).Report(result, nil))
	})
	var markdown bytes.Buffer
	mr := NewMarkdownReporter(cfg)
	mr.output = &markdown
	require.NoError(t, mr.Report(result, nil))

	assert.Regexp(t, `Total Packages\s+1\b`, console)
	assert.Contains(t, markdown.String(), "| Total Packages | 1 |")
	assert.Contains(t, console, coverage.Total)
	assert.Contains(t, markdown.String(), coverage.Total)

	for _, card := range coverageCards(&TemplateData{Coverage: result.Coverage}) {
		if card.Label == "Total Packages" {
			assert.Equal(t, "1", card.Value)
		}
	}
}
