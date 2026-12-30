package reporter

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Between them, the results have every section of the report.
func TestConsoleReporter_OutputFileGetsTheWholeReport(t *testing.T) {
	analyzed := regexp.MustCompile(`(?m)^Analyzed: .*$`)
	incomplete := &coverage.Incomplete{MissingModules: []coverage.MissingModule{{Name: ":core", Reason: "it does not compile"}}}
	results := map[string]*analyzer.AnalysisResult{
		"authors":     authorsResult(),
		"blame":       blameResult(),
		"churn":       churnResult(),
		"coverage":    coverageResult(incomplete),
		"custom":      measuredResult(t),
		"duplicates":  duplicatedResult(t, 2),
		"dashboard":   dashboardResult(),
		"languages":   polyglotResult(),
		"projects":    monorepoResult(),
		"suggestions": suggestionResult(),
	}
	for name, result := range results {
		t.Run(name, func(t *testing.T) {
			comp := presetComparison("relaxed", "strict")
			comp.NewIssues, comp.FixedIssues = result.Issues, result.Issues
			want := captureStdout(t, func() {
				require.NoError(t, NewConsoleReporter(&config.OutputConfig{Verbose: true}).Report(result, comp))
			})

			out := filepath.Join(t.TempDir(), "docs", "report.txt")
			stdout := captureStdout(t, func() {
				require.NoError(t, NewConsoleReporter(&config.OutputConfig{Verbose: true, OutputFile: out}).Report(result, comp))
			})
			assert.Empty(t, stdout)
			got, err := os.ReadFile(out)
			require.NoError(t, err)
			assert.Equal(t, analyzed.ReplaceAllString(want, ""), analyzed.ReplaceAllString(string(got), ""))
		})
	}
}
