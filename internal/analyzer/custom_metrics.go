package analyzer

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/formula"
)

// CustomMetric is a metric from the configuration with its values.
type CustomMetric struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Formula     string   `json:"formula"`
	Level       string   `json:"level"`               // "file", "package" or "project"
	Threshold   *float64 `json:"threshold,omitempty"` // Nil for a metric that reports no issues
	FlagWhen    string   `json:"flag_when,omitempty"` // "above" or "below"; set if Threshold is
	Severity    string   `json:"severity,omitempty"`  // Set if Threshold is

	// NotMeasured are the names in the formula that this run has no numbers for
	// at all, such as coverage with --quick.
	NotMeasured []string `json:"not_measured,omitempty"`

	Values []*MetricValue `json:"values"` // By path, or by project
}

// MetricValue is the value of a metric for one file, package or project.
type MetricValue struct {
	Path     string   `json:"path,omitempty"`     // Of the file or the package's directory
	Language string   `json:"language,omitempty"` // Set if there are several, unless the value is over more than one
	Projects []string `json:"projects,omitempty"` // Set only with --project all
	Value    *float64 `json:"value"`              // Nil if a number that the formula needs is missing
}

// Flags reports whether a value is on the wrong side of the threshold.
func (m *CustomMetric) Flags(value float64) bool {
	if m.Threshold == nil {
		return false
	}
	if m.FlagsBelow() {
		return value < *m.Threshold
	}
	return value > *m.Threshold
}

// FlagsBelow reports whether low values are the bad ones.
func (m *CustomMetric) FlagsBelow() bool {
	return config.CustomMetric{FlagWhen: m.FlagWhen}.FlagsBelow()
}

// Metric is a custom metric that is ready to be calculated.
type Metric struct {
	config.CustomMetric
	formula *formula.Formula
}

// NewMetrics reads the formulas of the metrics that are on.
func NewMetrics(configured []config.CustomMetric) ([]Metric, error) {
	var metrics []Metric
	for _, metric := range configured {
		if !metric.IsEnabled() {
			continue
		}
		parsed, err := metric.Parse()
		if err != nil {
			return nil, fmt.Errorf("custom metric %s: %w", metric.Name, err)
		}
		metrics = append(metrics, Metric{CustomMetric: metric, formula: parsed})
	}
	return metrics, nil
}

// UsesCoverage reports whether the formula needs the coverage of files.
func (m Metric) UsesCoverage() bool { return slices.Contains(m.formula.Names(), coverageName) }

// MetricOptions is how to report the issues of custom metrics.
type MetricOptions struct {
	Root string // Directory that messages show paths relative to
	IssueFilter
}

// AddCustomMetrics calculates the metrics, and adds an issue for each value
// beyond its threshold. A diff-based run only has the files that changed, so it
// leaves out the metrics of packages and projects.
func AddCustomMetrics(result *AnalysisResult, metrics []Metric, opts MetricOptions) {
	scopes := map[formula.Level][]*metricScope{}
	var issues []*Issue
	for _, metric := range metrics {
		level := metric.LevelOrDefault()
		if result.Scope != nil && level != formula.File {
			continue
		}
		if scopes[level] == nil {
			scopes[level] = scopesOf(result, level)
			for _, scope := range scopes[level] {
				scope.duplicates = result.Duplicates != nil
			}
		}
		calculated := metric.over(scopes[level])
		calculated.NotMeasured = notMeasured(result, metric.formula.Names())
		result.CustomMetrics = append(result.CustomMetrics, calculated)
		issues = append(issues, calculated.issues(opts.Root)...)
	}
	opts.addTo(result, issues)
}

// over calculates the metric for each of the scopes.
func (m Metric) over(scopes []*metricScope) *CustomMetric {
	calculated := &CustomMetric{
		Name: m.Name, Description: m.Description, Formula: m.Formula, Level: string(m.LevelOrDefault()),
		Values: make([]*MetricValue, 0, len(scopes)),
	}
	if m.Threshold != nil {
		calculated.Threshold, calculated.Severity = m.Threshold, m.Severity
		calculated.FlagWhen = cmp.Or(m.FlagWhen, config.FlagAbove)
	}
	for _, scope := range scopes {
		value := scope.about
		if number, ok := m.formula.Eval(scope); ok {
			number = withoutNoise(number)
			value.Value = &number
		}
		calculated.Values = append(calculated.Values, &value)
	}
	return calculated
}

// withoutNoise rounds away what is left over from calculating with binary
// fractions, so that 0.1 + 0.2 is not above 0.3.
func withoutNoise(number float64) float64 {
	const digits, bits = 12, 64
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(number, 'g', digits, bits), bits)
	if err != nil || rounded == 0 { // Also without the sign of -0
		return 0
	}
	return rounded
}

// issues returns an issue for each value beyond the threshold. Those about
// packages and projects have no file, so .cra-ignore finds them by their
// message. It names them, and leaves out what changes from run to run.
func (m *CustomMetric) issues(root string) []*Issue {
	var issues []*Issue
	for _, value := range m.Values {
		if value.Value == nil || !m.Flags(*value.Value) {
			continue
		}
		issue := &Issue{
			Severity: m.Severity, Type: m.Name, Language: value.Language, Projects: value.Projects,
			Value: wholeNumber(*value.Value), Threshold: wholeNumber(*m.Threshold),
			ExactValue: value.Value, ExactThreshold: m.Threshold,
		}
		problem := "is too high"
		if m.FlagsBelow() {
			problem = "is too low"
		}
		switch {
		case m.Level == string(formula.File):
			issue.File = value.Path
			issue.Message = fmt.Sprintf("%s %s: %s", m.Name, problem, m.Description)
		case m.Level == string(formula.Package):
			issue.Message = fmt.Sprintf("%s of package %s %s", m.Name, relativeTo(root, value.Path), problem)
		case len(value.Projects) > 0:
			issue.Message = fmt.Sprintf("%s of project %s %s", m.Name, value.Projects[0], problem)
		default:
			issue.Message = fmt.Sprintf("%s %s", m.Name, problem)
		}
		issues = append(issues, issue)
	}
	return issues
}

// wholeNumber cuts the decimals off, and what an int can't hold.
func wholeNumber(number float64) int {
	return int(max(math.MinInt32, min(math.MaxInt32, number)))
}

// relativeTo returns the path as seen from root, with slashes.
func relativeTo(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil {
		path = rel
	}
	return filepath.ToSlash(path)
}

// metricsOver returns the metrics with the values of a part of the result. It
// leaves out those that have none, such as one over all languages.
func metricsOver(metrics []*CustomMetric, has func(tags) bool) []*CustomMetric {
	var parts []*CustomMetric
	for _, metric := range metrics {
		part := *metric
		part.Values = filter(metric.Values, func(v *MetricValue) bool { return has(tags{v.Language, v.Projects}) })
		if len(part.Values) > 0 {
			parts = append(parts, &part)
		}
	}
	return parts
}

// scopesOf returns what the metrics of a level are calculated for.
func scopesOf(result *AnalysisResult, level formula.Level) []*metricScope {
	switch level {
	case formula.Package:
		return packageScopes(result.Files)
	case formula.Project:
		return projectScopes(result)
	}
	scopes := make([]*metricScope, 0, len(result.Files))
	for _, file := range result.Files {
		scopes = append(scopes, newMetricScope(file.Path, []*FileAnalysis{file}))
	}
	return scopes
}

func packageScopes(files []*FileAnalysis) []*metricScope {
	packages := map[string][]*FileAnalysis{}
	for _, file := range files {
		dir := filepath.Dir(file.Path)
		packages[dir] = append(packages[dir], file)
	}
	scopes := make([]*metricScope, 0, len(packages))
	for _, dir := range slices.Sorted(maps.Keys(packages)) {
		scopes = append(scopes, newMetricScope(dir, packages[dir]))
	}
	return scopes
}

// projectScopes returns one scope, or one for each project if there are several.
func projectScopes(result *AnalysisResult) []*metricScope {
	if result.Projects == nil {
		return []*metricScope{projectScope(result)}
	}
	scopes := make([]*metricScope, 0, len(result.Projects))
	for _, project := range result.Projects {
		scope := projectScope(result.ForProject(project.Name))
		scope.about.Projects = []string{project.Name}
		scopes = append(scopes, scope)
	}
	return scopes
}
