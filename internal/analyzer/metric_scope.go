package analyzer

import (
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/formula"
	"github.com/daniel-munoz/code-review-assistant/internal/maintainability"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// Names in formulas whose values don't add up over files.
const (
	coverageName        = "coverage"
	maintainabilityName = "maintainability"
)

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
	case maintainabilityName:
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

// functionValues are the numbers that functions have, by name. All of them have
// all but the maintainability index.
var functionValues = map[string]func(*parser.FunctionMetrics) float64{
	"complexity":      func(fn *parser.FunctionMetrics) float64 { return float64(fn.Complexity) },
	"parameters":      func(fn *parser.FunctionMetrics) float64 { return float64(fn.Parameters) },
	"return_values":   func(fn *parser.FunctionMetrics) float64 { return float64(fn.ReturnValues) },
	"function_lines":  func(fn *parser.FunctionMetrics) float64 { return float64(fn.Lines) },
	"halstead_volume": func(fn *parser.FunctionMetrics) float64 { return fn.HalsteadVolume },
}

func functionValue(fn *parser.FunctionMetrics, name string) (float64, bool) {
	if name == maintainabilityName {
		return valueOf(fn.Maintainability)
	}
	if read := functionValues[name]; read != nil {
		return read(fn), true
	}
	return 0, false
}

// fileValues are the numbers that all files have, by name.
var fileValues = map[string]func(*FileAnalysis) int{
	"lines":         func(f *FileAnalysis) int { return f.Metrics.TotalLines },
	"loc":           func(f *FileAnalysis) int { return f.Metrics.CodeLines },
	"comment_lines": func(f *FileAnalysis) int { return f.Metrics.CommentLines },
	"blank_lines":   func(f *FileAnalysis) int { return f.Metrics.BlankLines },
	"functions":     func(f *FileAnalysis) int { return len(f.Metrics.Functions) },
	"imports":       func(f *FileAnalysis) int { return len(f.Metrics.Imports) },
}

// churnValues are the numbers of files whose churn was measured, by name.
var churnValues = map[string]func(*FileChurn) float64{
	"changed_lines": func(c *FileChurn) float64 { return float64(c.LinesAdded + c.LinesRemoved) },
	"commits":       func(c *FileChurn) float64 { return float64(c.Commits) },
	"churn":         func(c *FileChurn) float64 { return c.Percent },
}

// fileValue returns a number that a file has, or false if it was not measured.
func (s *metricScope) fileValue(file *FileAnalysis, name string) (value float64, measured bool) {
	if read := fileValues[name]; read != nil {
		return float64(read(file)), true
	}
	if read := churnValues[name]; read != nil && file.Churn != nil {
		return read(file.Churn), true
	}
	switch {
	case name == "duplicated_lines":
		value, measured = float64(file.DuplicatedLines), s.duplicates
	case name == "hotspot" && file.Hotspot != nil:
		value, measured = file.Hotspot.Score, true
	case name == coverageName && isMeasured(file.Coverage):
		value, measured = file.Coverage.Coverage, true
	}
	return value, measured
}

func valueOf(number *float64) (float64, bool) {
	if number == nil {
		return 0, false
	}
	return *number, true
}
