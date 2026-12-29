package orchestrator

import (
	"fmt"
	"io"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
)

// fullResult analyzes everything that a run without a diff covers.
func (o *Orchestrator) fullResult(targetPath string) (*analyzer.AnalysisResult, error) {
	o.readHistory(targetPath)
	result, err := o.analyzeProject(targetPath)
	if err != nil {
		return nil, fmt.Errorf("analysis failed: %w", err)
	}
	if result == nil {
		return nil, o.noFilesError(targetPath)
	}
	o.describe(result, targetPath)
	return result, nil
}

// Analyze is Rerun without the report: it only returns the result.
func (o *Orchestrator) Analyze(targetPath string) (*analyzer.AnalysisResult, error) {
	o.reuse.begin()
	defer o.reuse.end()
	if err := o.startAgain(targetPath); err != nil {
		return nil, err
	}
	if o.config.Analysis.Diff.Enabled() {
		return o.diffResult(targetPath)
	}
	o.noteScope(targetPath)
	o.status.Start()
	defer o.status.Stop()
	defer o.status.Clear()
	return o.fullResult(targetPath)
}

// Silence turns off the notes and warnings of this run.
func (o *Orchestrator) Silence() { o.stderr = io.Discard }

// ParseErrors returns why files were left out of the analysis.
func (o *Orchestrator) ParseErrors() []error {
	errs := slices.Clone(o.parseErrors)
	for _, run := range o.runs {
		errs = append(errs, run.ParseErrors()...)
	}
	return errs
}
