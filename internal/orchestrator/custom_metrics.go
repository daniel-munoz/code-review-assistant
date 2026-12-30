package orchestrator

import (
	"path/filepath"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
)

// setUpMetrics reads the formulas of the custom metrics, for this run and the
// ones it holds.
func (o *Orchestrator) setUpMetrics() error {
	metrics, err := analyzer.NewMetrics(o.config.CustomMetrics)
	if err != nil {
		return err
	}
	o.metrics = metrics
	for _, run := range o.runs {
		run.metrics = metrics
	}
	return nil
}

// addCustomMetrics calculates the metrics over the whole run.
func (o *Orchestrator) addCustomMetrics(result *analyzer.AnalysisResult, targetPath string) {
	if len(o.metrics) == 0 || o.config.Output.DepGraphFormat != "" {
		return
	}
	o.status.Update("[METRICS] Calculating custom metrics...")
	defer o.log.Phase("metrics")()
	analyzer.AddCustomMetrics(result, o.metrics, analyzer.MetricOptions{
		Root: targetPath, IssueFilter: o.issueFilter(result, targetPath),
	})
}

// addFileCoverage gives each file the coverage result that covers it, if a
// custom metric needs that. Only the run for a language knows how they match.
func (o *Orchestrator) addFileCoverage(result *analyzer.AnalysisResult, targetPath string) {
	if result.Coverage == nil || !slices.ContainsFunc(o.metrics, analyzer.Metric.UsesCoverage) {
		return
	}
	locator, perPackage := o.lang.(language.CoverageLocator)
	byName := map[string]*analyzer.PackageCoverage{}
	for _, covered := range result.Coverage.Packages {
		name := covered.PackagePath
		if !perPackage {
			if !filepath.IsAbs(name) {
				name = filepath.Join(o.projectDir(targetPath), name)
			}
			name = realPath(name)
		}
		byName[name] = covered
	}
	for _, file := range result.Files {
		if perPackage {
			file.Coverage = byName[locator.CoverageName(file.Metrics)]
		} else {
			file.Coverage = byName[realPath(file.Path)]
		}
	}
}

// realPath returns the path without symbolic links, so that two paths to the
// same file compare. It returns a path that doesn't exist as it is.
func realPath(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}
