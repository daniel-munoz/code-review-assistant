package analyzer

import (
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/formula"
	"github.com/daniel-munoz/code-review-assistant/internal/maintainability"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// coverageName is the name of the coverage in formulas.
const coverageName = "coverage"

// metricScope has the numbers of a file, a package or a project for formulas.
type metricScope struct {
	files    []*FileAnalysis
	coverage []*PackageCoverage // The results that were measured, each once
	average  *float64           // Of the coverage; nil if there is none

	duplicates bool // They were looked for

	about MetricValue // Without the value
}

// newMetricScope returns the scope of one file, or of the files in a directory.
func newMetricScope(path string, files []*FileAnalysis) *metricScope {
	scope := &metricScope{files: files, about: MetricValue{Path: path, Language: files[0].Language}}
	for _, file := range files {
		if file.Language != scope.about.Language {
			scope.about.Language = "" // More than one
		}
		for _, project := range file.Projects {
			if !slices.Contains(scope.about.Projects, project) {
				scope.about.Projects = append(scope.about.Projects, project)
			}
		}
		if isMeasured(file.Coverage) && !slices.Contains(scope.coverage, file.Coverage) {
			scope.coverage = append(scope.coverage, file.Coverage)
		}
	}
	if len(scope.coverage) > 0 {
		sum := 0.0
		for _, covered := range scope.coverage {
			sum += covered.Coverage
		}
		average := sum / float64(len(scope.coverage))
		scope.average = &average
	}
	return scope
}

// projectScope returns the scope of everything in the result. Its coverage is
// the average that the report shows.
func projectScope(result *AnalysisResult) *metricScope {
	scope := &metricScope{files: result.Files}
	if result.Coverage != nil {
		scope.coverage = filter(result.Coverage.Packages, isMeasured)
		if len(scope.coverage) > 0 {
			scope.average = &result.Coverage.AverageCoverage
		}
	}
	return scope
}

func isMeasured(covered *PackageCoverage) bool {
	return covered != nil && covered.Error == "" && !covered.Skipped && covered.PackagePath != coverage.Total
}

// notMeasured returns the names that a run has no numbers for.
func notMeasured(result *AnalysisResult, names []string) []string {
	missing := map[string]bool{
		coverageName:       result.Coverage == nil,
		"changed_lines":    result.Churn == nil,
		"churn":            result.Churn == nil,
		"commits":          result.Churn == nil,
		"hotspot":          result.Hotspots == nil,
		"duplicated_lines": result.Duplicates == nil,
	}
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !missing[name] })
}

// Value implements formula.Scope.
func (s *metricScope) Value(name string) (float64, bool) {
	switch name {
	case coverageName:
		return valueOf(s.average)
	case "maintainability":
		return s.maintainability()
	}
	// The rest adds up, except for what only files have.
	sum, measured := 0.0, false
	for _, file := range s.files {
		if value, ok := s.fileValue(file, name); ok {
			sum += value
			measured = true
		}
	}
	return sum, measured
}

// maintainability averages over files, like the scores in the reports.
func (s *metricScope) maintainability() (float64, bool) {
	var scores []float64
	for _, file := range s.files {
		if file.Maintainability != nil {
			scores = append(scores, *file.Maintainability)
		}
	}
	if len(scores) == 0 {
		return 0, false
	}
	return maintainability.Average(scores), true
}

// Items implements formula.Scope.
func (s *metricScope) Items(kind formula.Kind) []formula.Values {
	var items []formula.Values
	switch kind {
	case formula.Coverages:
		for _, covered := range s.coverage {
			items = append(items, func(string) (float64, bool) { return covered.Coverage, true })
		}
	case formula.Files:
		for _, file := range s.files {
			items = append(items, func(name string) (float64, bool) { return s.fileValue(file, name) })
		}
	case formula.Functions:
		for _, file := range s.files {
			for _, fn := range file.Metrics.Functions {
				items = append(items, func(name string) (float64, bool) {
					if value, ok := functionValue(fn, name); ok {
						return value, true
					}
					return s.fileValue(file, name)
				})
			}
		}
	}
	return items
}

func functionValue(fn *parser.FunctionMetrics, name string) (float64, bool) {
	switch name {
	case "complexity":
		return float64(fn.Complexity), true
	case "parameters":
		return float64(fn.Parameters), true
	case "return_values":
		return float64(fn.ReturnValues), true
	case "function_lines":
		return float64(fn.Lines), true
	case "halstead_volume":
		return fn.HalsteadVolume, true
	case "maintainability":
		return valueOf(fn.Maintainability)
	}
	return 0, false
}

// fileValue returns a number that a file has, or false if it was not measured.
func (s *metricScope) fileValue(file *FileAnalysis, name string) (float64, bool) {
	metrics := file.Metrics
	switch name {
	case "lines":
		return float64(metrics.TotalLines), true
	case "loc":
		return float64(metrics.CodeLines), true
	case "comment_lines":
		return float64(metrics.CommentLines), true
	case "blank_lines":
		return float64(metrics.BlankLines), true
	case "functions":
		return float64(len(metrics.Functions)), true
	case "imports":
		return float64(len(metrics.Imports)), true
	case "duplicated_lines":
		return float64(file.DuplicatedLines), s.duplicates
	case coverageName:
		if isMeasured(file.Coverage) {
			return file.Coverage.Coverage, true
		}
	case "hotspot":
		if file.Hotspot != nil {
			return file.Hotspot.Score, true
		}
	default:
		return churnValue(file.Churn, name)
	}
	return 0, false
}

func churnValue(churn *FileChurn, name string) (float64, bool) {
	if churn == nil {
		return 0, false
	}
	switch name {
	case "changed_lines":
		return float64(churn.LinesAdded + churn.LinesRemoved), true
	case "commits":
		return float64(churn.Commits), true
	case "churn":
		return churn.Percent, true
	}
	return 0, false
}

func valueOf(number *float64) (float64, bool) {
	if number == nil {
		return 0, false
	}
	return *number, true
}
