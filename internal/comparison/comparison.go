package comparison

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// How notes name a run without --language all, and one without --project all.
const (
	oneLanguage = "one language"
	oneProject  = "one project"
)

// Comparator compares analysis results to identify trends and changes.
//
// The comparator takes two AnalysisResults (current and previous) and
// generates a ComparisonResult showing:
//   - Metric deltas (changes in numeric values)
//   - Trends (improving, worsening, or stable)
//   - Issue changes (new issues, fixed issues)
//
// Used for historical comparison when --compare flag is used.
type Comparator struct {
	stableThreshold float64 // Percentage change threshold for "stable" (default: 5%)
}

// NewComparator creates a new comparator with the given stable threshold.
//
// The stable threshold determines what percentage change is considered
// "stable" vs "improving/worsening". For example, with a 5% threshold:
//   - Complexity change of 2% is "stable"
//   - Complexity change of 8% is "improving" or "worsening"
//
// Parameters:
//   - stableThreshold: Percentage (0-100) for stable detection (e.g., 5.0 for 5%)
//
// Example:
//
//	comp := NewComparator(5.0)
//	result := comp.Compare(currentResult, previousResult)
func NewComparator(stableThreshold float64) *Comparator {
	if stableThreshold <= 0 {
		stableThreshold = 5.0 // Default to 5%
	}
	return &Comparator{
		stableThreshold: stableThreshold,
	}
}

// Compare generates a comparison between current and previous analysis results.
//
// Returns nil if previous is nil (nothing to compare against).
// Calculates deltas for all metrics, detects trends, and categorizes issues.
//
// Parameters:
//   - current: The current analysis result
//   - previous: The previous analysis result to compare against
//   - previousTimestamp: The timestamp of the previous report
//
// Returns:
//   - ComparisonResult with deltas, trends, and issue changes
//
// Example:
//
//	comp := NewComparator(5.0)
//	comparison := comp.Compare(currentResult, previousResult, previousTimestamp)
//	if comparison.Trends.Complexity == TrendImproving {
//	    fmt.Println("Complexity is improving!")
//	}
func (c *Comparator) Compare(current, previous *analyzer.AnalysisResult, previousTimestamp time.Time) *ComparisonResult {
	if previous == nil {
		return nil
	}

	result := &ComparisonResult{
		Current:           current,
		Previous:          previous,
		PreviousTimestamp: previousTimestamp,
	}

	// Calculate metric deltas
	result.Deltas = c.calculateDeltas(current, previous)

	// Detect trends
	result.Trends = c.detectTrends(result.Deltas)

	// Categorize issues
	result.NewIssues, result.FixedIssues = c.categorizeIssues(current.Issues, previous.Issues)
	result.FixedIssues = c.withoutIgnored(result.FixedIssues, current.Ignored)

	return result
}

// calculateDeltas computes the difference between current and previous metrics.
func (c *Comparator) calculateDeltas(current, previous *analyzer.AnalysisResult) *MetricDeltas {
	deltas := &MetricDeltas{}

	// File metrics
	deltas.TotalFiles = IntDelta{
		Previous: previous.TotalFiles,
		Current:  current.TotalFiles,
		Change:   current.TotalFiles - previous.TotalFiles,
	}
	deltas.TotalFiles.Percent = c.percentChange(deltas.TotalFiles.Previous, deltas.TotalFiles.Current)

	deltas.TotalLines = IntDelta{
		Previous: previous.TotalLines,
		Current:  current.TotalLines,
		Change:   current.TotalLines - previous.TotalLines,
	}
	deltas.TotalLines.Percent = c.percentChange(deltas.TotalLines.Previous, deltas.TotalLines.Current)

	deltas.TotalFunctions = IntDelta{
		Previous: previous.TotalFunctions,
		Current:  current.TotalFunctions,
		Change:   current.TotalFunctions - previous.TotalFunctions,
	}
	deltas.TotalFunctions.Percent = c.percentChange(deltas.TotalFunctions.Previous, deltas.TotalFunctions.Current)

	// Complexity metrics
	if current.Metrics != nil && previous.Metrics != nil {
		deltas.AvgComplexity = FloatDelta{
			Previous: previous.Metrics.AverageComplexity,
			Current:  current.Metrics.AverageComplexity,
			Change:   current.Metrics.AverageComplexity - previous.Metrics.AverageComplexity,
		}
		deltas.AvgComplexity.Percent = c.percentChange(
			int(deltas.AvgComplexity.Previous*constants.PercentageMultiplier),
			int(deltas.AvgComplexity.Current*constants.PercentageMultiplier),
		)
	}

	// Coverage metrics
	if current.Coverage != nil && previous.Coverage != nil {
		deltas.AvgCoverage = FloatDelta{
			Previous: previous.Coverage.AverageCoverage,
			Current:  current.Coverage.AverageCoverage,
			Change:   current.Coverage.AverageCoverage - previous.Coverage.AverageCoverage,
		}
		deltas.AvgCoverage.Percent = c.percentChange(
			int(deltas.AvgCoverage.Previous*constants.PercentageMultiplier),
			int(deltas.AvgCoverage.Current*constants.PercentageMultiplier),
		)
	}

	// Issue count
	deltas.IssueCount = IntDelta{
		Previous: len(previous.Issues),
		Current:  len(current.Issues),
		Change:   len(current.Issues) - len(previous.Issues),
	}
	deltas.IssueCount.Percent = c.percentChange(deltas.IssueCount.Previous, deltas.IssueCount.Current)

	return deltas
}

// detectTrends analyzes deltas to determine if metrics are improving, worsening, or stable.
func (c *Comparator) detectTrends(deltas *MetricDeltas) *Trends {
	trends := &Trends{}

	// Complexity: Lower is better
	trends.Complexity = c.detectTrend(deltas.AvgComplexity.Percent, false)

	// Coverage: Higher is better
	trends.Coverage = c.detectTrend(deltas.AvgCoverage.Percent, true)

	// Issues: Lower is better
	trends.IssueCount = c.detectTrend(deltas.IssueCount.Percent, false)

	return trends
}

// detectTrend determines the trend direction based on percent change.
//
// Parameters:
//   - percentChange: The percentage change (can be positive or negative)
//   - higherIsBetter: True if higher values are better (e.g., coverage), false otherwise (e.g., complexity)
//
// Returns:
//   - TrendImproving if the change is in the good direction and exceeds threshold
//   - TrendWorsening if the change is in the bad direction and exceeds threshold
//   - TrendStable if the absolute change is within the stable threshold
func (c *Comparator) detectTrend(percentChange float64, higherIsBetter bool) TrendDirection {
	absChange := percentChange
	if absChange < 0 {
		absChange = -absChange
	}

	// Within stable threshold?
	if absChange <= c.stableThreshold {
		return TrendStable
	}

	// Determine if improving or worsening
	if higherIsBetter {
		if percentChange > 0 {
			return TrendImproving
		}
		return TrendWorsening
	}

	// Lower is better
	if percentChange < 0 {
		return TrendImproving
	}
	return TrendWorsening
}

// categorizeIssues compares current and previous issues to find new and fixed issues.
//
// Issues are matched by: Type + File + Line + Function
// - New issues: In current but not in previous
// - Fixed issues: In previous but not in current
func (c *Comparator) categorizeIssues(current, previous []*analyzer.Issue) ([]*analyzer.Issue, []*analyzer.Issue) {
	// Create a map of previous issues for fast lookup
	prevMap := make(map[string]*analyzer.Issue)
	for _, issue := range previous {
		key := c.issueKey(issue)
		prevMap[key] = issue
	}

	// Find new issues (in current but not in previous)
	newIssues := make([]*analyzer.Issue, 0)
	currMap := make(map[string]bool)
	for _, issue := range current {
		key := c.issueKey(issue)
		currMap[key] = true
		if _, exists := prevMap[key]; !exists {
			newIssues = append(newIssues, issue)
		}
	}

	// Find fixed issues (in previous but not in current)
	fixedIssues := make([]*analyzer.Issue, 0)
	for _, issue := range previous {
		key := c.issueKey(issue)
		if !currMap[key] {
			fixedIssues = append(fixedIssues, issue)
		}
	}

	return newIssues, fixedIssues
}

// withoutIgnored leaves out of the fixed issues those that are still there, but
// ignored since the previous run.
func (c *Comparator) withoutIgnored(fixed, ignored []*analyzer.Issue) []*analyzer.Issue {
	keys := map[string]bool{}
	for _, issue := range ignored {
		keys[c.issueKey(issue)] = true
	}
	return slices.DeleteFunc(fixed, func(issue *analyzer.Issue) bool { return keys[c.issueKey(issue)] })
}

// issueKey generates a unique key for an issue based on type, file, line, and function.
// The language and the projects count only for an issue without a file, which
// could otherwise be about any of them.
// Those of custom metrics name their package or project in the message, which has
// no numbers.
func (c *Comparator) issueKey(issue *analyzer.Issue) string {
	if issue.File == "" && issue.ExactValue != nil {
		return issue.Type + "|" + issue.Message
	}
	if issue.File == "" && issue.Language != "" {
		return strings.Join(append([]string{issue.Type, issue.Language}, issue.Projects...), "|")
	}
	return issue.Type + "|" + issue.File + "|" + string(rune(issue.Line)) + "|" + issue.Function
}

// percentChange calculates the percentage change between two values.
func (c *Comparator) percentChange(previous, current int) float64 {
	if previous == 0 {
		if current == 0 {
			return 0
		}
		return constants.PercentageMultiplier // Changed from 0 to something
	}
	return (float64(current-previous) / float64(previous)) * constants.PercentageMultiplier
}

// ComparisonResult contains the results of comparing two analysis runs.
type ComparisonResult struct {
	Current           *analyzer.AnalysisResult
	Previous          *analyzer.AnalysisResult
	PreviousTimestamp time.Time // Timestamp of the previous report
	Deltas            *MetricDeltas
	Trends            *Trends
	NewIssues         []*analyzer.Issue
	FixedIssues       []*analyzer.Issue
}

// PresetMismatch reports the presets of the previous and current runs (an
// empty preset is shown as "none") and whether they differ.
func (r *ComparisonResult) PresetMismatch() (previous, current string, mismatch bool) {
	previous, current = presetOrNone(r.Previous), presetOrNone(r.Current)
	return previous, current, previous != current
}

// PresetMismatchNote explains a preset mismatch, or returns "" when the two
// runs used the same preset.
func (r *ComparisonResult) PresetMismatchNote() string {
	previous, current, mismatch := r.PresetMismatch()
	if !mismatch {
		return ""
	}
	return fmt.Sprintf("comparing runs with different presets (%s → %s); deltas include rule changes", previous, current)
}

// LanguageMismatchNote warns that the runs analyzed different languages, or
// returns "" when they didn't. A run over one language doesn't record which.
// Different projects have a note of their own instead.
func (r *ComparisonResult) LanguageMismatchNote() string {
	previous, current := languagesOf(r.Previous), languagesOf(r.Current)
	if previous == current || r.ProjectMismatchNote() != "" {
		return ""
	}
	return fmt.Sprintf("comparing runs over different languages (%s → %s); deltas include the added or removed files", previous, current)
}

// ProjectMismatchNote warns that the runs analyzed different projects of a
// repository, or returns "" when they didn't.
func (r *ComparisonResult) ProjectMismatchNote() string {
	previous, current := projectsOf(r.Previous), projectsOf(r.Current)
	if previous == current {
		return ""
	}
	return fmt.Sprintf("comparing runs over different projects (%s → %s); deltas include the added or removed files", previous, current)
}

// projectsOf names the projects of a run, or oneProject.
func projectsOf(result *analyzer.AnalysisResult) string {
	if result == nil || result.Projects == nil {
		return oneProject
	}
	return strings.Join(projectNames(result), ", ")
}

func projectNames(result *analyzer.AnalysisResult) []string {
	var names []string
	for _, summary := range result.Projects {
		names = append(names, summary.Name)
	}
	return names
}

// languagesOf names the languages of a run, or oneLanguage.
func languagesOf(result *analyzer.AnalysisResult) string {
	if result == nil || result.Languages == nil {
		return oneLanguage
	}
	return strings.Join(languageNames(result), ", ")
}

func languageNames(result *analyzer.AnalysisResult) []string {
	var names []string
	for _, summary := range result.Languages {
		names = append(names, summary.Language)
	}
	return names
}

// CoverageIncompleteNote warns that the coverage change can't be trusted
// because a run covered only part of the project, or returns "" when the
// compared coverage is complete.
func (r *ComparisonResult) CoverageIncompleteNote() string {
	if r.Previous == nil || r.Current == nil || r.Previous.Coverage == nil || r.Current.Coverage == nil {
		return ""
	}
	previous, current := r.Previous.Coverage.Incomplete != nil, r.Current.Coverage.Incomplete != nil
	var runs string
	switch {
	case previous && current:
		runs = "both runs"
	case previous:
		runs = "the previous run"
	case current:
		runs = "the current run"
	default:
		return ""
	}
	return fmt.Sprintf("coverage is incomplete in %s; its change may not be real", runs)
}

func presetOrNone(result *analyzer.AnalysisResult) string {
	if result == nil || result.Preset == "" {
		return "none"
	}
	return result.Preset
}

// MetricDeltas contains the changes in metrics between two runs.
type MetricDeltas struct {
	TotalFiles     IntDelta
	TotalLines     IntDelta
	TotalFunctions IntDelta
	AvgComplexity  FloatDelta
	AvgCoverage    FloatDelta
	IssueCount     IntDelta
}

// IntDelta represents a change in an integer metric.
type IntDelta struct {
	Previous int
	Current  int
	Change   int
	Percent  float64
}

// FloatDelta represents a change in a float metric.
type FloatDelta struct {
	Previous float64
	Current  float64
	Change   float64
	Percent  float64
}

// Trends indicates the direction of change for key metrics.
type Trends struct {
	Complexity TrendDirection
	Coverage   TrendDirection
	IssueCount TrendDirection
}

// TrendDirection indicates whether a metric is improving, worsening, or stable.
type TrendDirection int

const (
	TrendStable TrendDirection = iota
	TrendImproving
	TrendWorsening

	// Only a History uses these. --compare writes the numbers to JSON, so the
	// order must not change.
	TrendIncreasing // A size grew, which is neither good nor bad
	TrendDecreasing // A size shrank
	TrendUnknown    // Fewer than two runs measured the metric
)

// trendTexts holds the name and icon of each direction.
var trendTexts = map[TrendDirection]struct{ name, icon string }{
	TrendStable:     {"STABLE", "➡️"},
	TrendImproving:  {"IMPROVING", "✅"},
	TrendWorsening:  {"WORSENING", "📉"},
	TrendIncreasing: {"INCREASING", "🔼"},
	TrendDecreasing: {"DECREASING", "🔽"},
	TrendUnknown:    {"UNKNOWN", "❓"},
}

// String returns a human-readable representation of the trend.
func (t TrendDirection) String() string {
	if text, ok := trendTexts[t]; ok {
		return text.name
	}
	return trendTexts[TrendUnknown].name
}

// Icon returns an emoji icon representing the trend.
func (t TrendDirection) Icon() string {
	if text, ok := trendTexts[t]; ok {
		return text.icon
	}
	return trendTexts[TrendUnknown].icon
}
