package orchestrator

import (
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/suggest"
)

// addSuggestions adds how to refactor functions to the issues about them, if
// asked for.
func (o *Orchestrator) addSuggestions(result *analyzer.AnalysisResult) {
	if !o.config.Analysis.Suggestions || o.config.Output.DepGraphFormat != "" {
		return
	}
	o.status.Update("[SUGGESTIONS] Looking for code to refactor...")
	defer o.log.Phase("suggestions")()
	analyzer.AddSuggestions(result, analyzer.SuggestionOptions{
		Files: o.filesOf(result), Limits: o.functionLimits, Workers: o.config.Analysis.Workers,
	})
}

// functionLimits returns the limits for the function that an issue is about. A
// project can have its own.
func (o *Orchestrator) functionLimits(issue *analyzer.Issue) suggest.Limits {
	cfg := o.config.Analysis
	for _, run := range o.allRuns() {
		if run.project != nil && slices.Contains(issue.Projects, run.project.Name) {
			cfg = run.config.Analysis
			break
		}
	}
	return suggest.Limits{Lines: cfg.LongFunctionThreshold, Complexity: cfg.ComplexityThreshold}
}
