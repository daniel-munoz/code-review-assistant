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
	byKey := map[string]*analyzer.PackageCoverage{}
	for _, covered := range result.Coverage.Packages {
		byKey[o.coverageKey(targetPath, covered.PackagePath)] = covered
	}
	for _, file := range result.Files {
		file.Coverage = byKey[o.fileCoverageKey(file)]
	}
}

// coverageScope tells for a diff run which coverage results are about the
// changed files. The tests run for the whole project.
func (o *Orchestrator) coverageScope(targetPath string) analyzer.CoverageScope {
	return func(files []*analyzer.FileAnalysis) func(string) bool {
		keys := make(map[string]bool, len(files))
		for _, file := range files {
			keys[o.fileCoverageKey(file)] = true
		}
		return func(packagePath string) bool { return keys[o.coverageKey(targetPath, packagePath)] }
	}
}

// coverageKey returns a name for a coverage result that is the same as the
// fileCoverageKey of the files that it covers.
func (o *Orchestrator) coverageKey(targetPath, packagePath string) string {
	if _, perPackage := o.lang.(language.CoverageLocator); perPackage {
		return packagePath
	}
	if !filepath.IsAbs(packagePath) {
		packagePath = filepath.Join(o.projectDir(targetPath), packagePath)
	}
	return realPath(packagePath)
}

func (o *Orchestrator) fileCoverageKey(file *analyzer.FileAnalysis) string {
	if locator, perPackage := o.lang.(language.CoverageLocator); perPackage {
		return locator.CoverageName(file.Metrics)
	}
	return realPath(file.Path)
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
