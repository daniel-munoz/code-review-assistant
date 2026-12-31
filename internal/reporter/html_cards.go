package reporter

import (
	"fmt"
	"strconv"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// IDs of the elements that stat cards link to.
const (
	anchorIssues           = "issues"
	anchorAggregateMetrics = "aggregate-metrics"
	anchorLargestFiles     = "largest-files"
	anchorComplexFunctions = "complex-functions"
	anchorCoveragePackages = "coverage-packages"
	anchorCoverageChart    = "coverage-by-package"
	anchorPackageDetails   = "package-details"
	anchorDependencyGraph  = "dependency-graph"
	anchorDeclaredDeps     = "declared-dependencies"
	anchorCircularDeps     = "circular-dependencies"
	anchorMaintainability  = "maintainability"
)

// StatCard is one number at the top of a dashboard section.
type StatCard struct {
	Label     string
	Value     string
	Secondary string
	Tone      string // "danger", "warning", "primary" or empty

	Target   string // ID of the element with the details, empty for no link
	Severity string // Issue filter to apply when the link is followed
	Detector string // Issue filter to apply when the link is followed
}

// StatCards holds the cards of each dashboard section.
type StatCards struct {
	Summary      []StatCard
	Metrics      []StatCard
	Churn        []StatCard
	Hotspots     []StatCard
	Coverage     []StatCard
	Dependencies []StatCard
	Issues       []StatCard

	Maintainability []StatCard
	Duplicates      []StatCard
	CustomMetrics   []StatCard
}

// buildStatCards creates the stat cards. It links each one only to an element
// that this report contains.
func buildStatCards(data *TemplateData) StatCards {
	return StatCards{
		Summary:      summaryCards(data),
		Metrics:      metricsCards(data),
		Churn:        churnCards(data),
		Hotspots:     hotspotCards(data),
		Coverage:     coverageCards(data),
		Dependencies: dependencyCards(data),
		Issues:       issueCards(data),

		Maintainability: maintainabilityCards(data),
		Duplicates:      duplicateCards(data),
		CustomMetrics:   customMetricCards(data),
	}
}

func summaryCards(data *TemplateData) []StatCard {
	cards := []StatCard{
		{Label: "Total Files", Value: formatNumber(data.TotalFiles), Target: largestFilesAnchor(data)},
		{
			Label:     "Total Lines",
			Value:     formatNumber(data.TotalLines),
			Secondary: fmt.Sprintf("Code: %s (%s%%)", formatNumber(data.TotalCodeLines), formatFloat(data.CodePercent)),
			Target:    largestFilesAnchor(data),
		},
		{
			Label:     "Comment Lines",
			Value:     formatNumber(data.CommentLines),
			Secondary: formatFloat(data.CommentPercent) + "% of total",
			Target:    anchorIf(data.Metrics != nil, anchorAggregateMetrics),
		},
		{Label: "Total Functions", Value: formatNumber(data.TotalFunctions), Target: complexFunctionsAnchor(data)},
	}
	return append(cards, maintainabilityCard(data)...)
}

func metricsCards(data *TemplateData) []StatCard {
	if data.Metrics == nil {
		return nil
	}
	return []StatCard{
		{
			Label:     "Avg Function Length",
			Value:     formatFloat(data.Metrics.AverageFunctionLength),
			Secondary: fmt.Sprintf("95th percentile: %d lines", data.Metrics.FunctionLengthP95),
			Target:    complexFunctionsAnchor(data),
		},
		{
			Label:     "Avg Complexity",
			Value:     formatFloat(data.Metrics.AverageComplexity),
			Secondary: fmt.Sprintf("95th percentile: %d", data.Metrics.ComplexityP95),
			Target:    complexFunctionsAnchor(data),
		},
		detectorCard(data, StatCard{Label: "Comment Ratio", Value: formatFloat(data.Metrics.CommentRatio*constants.PercentageMultiplier) + "%"}, "low_comment_ratio"),
	}
}

func coverageCards(data *TemplateData) []StatCard {
	if data.Coverage == nil {
		return nil
	}

	target := ""
	switch {
	case data.Verbose:
		target = anchorCoveragePackages
	case data.ChartData != nil && data.ChartData.CoverageBreakdown != nil:
		target = anchorCoverageChart
	}

	cards := []StatCard{
		{Label: "Average Coverage", Value: formatAverageCoverage(data.Coverage), Target: target},
		{Label: "Total Packages", Value: strconv.Itoa(data.Coverage.PackageCount()), Target: target},
	}
	if count := data.Coverage.LowCoverageCount; count > 0 {
		cards = append(cards, detectorCard(data, warningCard("Below Threshold", count), "low_coverage"))
	}
	return cards
}

func dependencyCards(data *TemplateData) []StatCard {
	deps := data.Dependencies
	if deps == nil {
		return nil
	}

	target := ""
	switch {
	case data.Verbose:
		target = anchorPackageDetails
	case data.ChartData != nil && data.ChartData.DependencyGraph != nil:
		target = anchorDependencyGraph
	}

	cards := []StatCard{{Label: "Total Packages", Value: strconv.Itoa(deps.TotalPackages), Target: target}}
	if count := len(deps.DeclaredDependencies); count > 0 {
		cards = append(cards, StatCard{Label: "Declared Dependencies", Value: strconv.Itoa(count), Target: anchorDeclaredDeps})
	}
	if deps.HighImportCount > 0 {
		cards = append(cards, detectorCard(data, warningCard("High Import Count", deps.HighImportCount), "too_many_imports"))
	}
	if deps.HighExternalCount > 0 {
		cards = append(cards, detectorCard(data, warningCard("High External Deps", deps.HighExternalCount), "too_many_external_deps"))
	}
	if count := len(deps.CircularDependencies); count > 0 {
		cards = append(cards, StatCard{Label: "Circular Dependencies", Value: strconv.Itoa(count), Tone: "danger", Target: anchorCircularDeps})
	}
	return cards
}

func issueCards(data *TemplateData) []StatCard {
	card := func(label, severity, tone string, count int) StatCard {
		c := StatCard{Label: label, Value: strconv.Itoa(count), Tone: tone}
		if count > 0 {
			c.Target, c.Severity = anchorIssues, severity
		}
		return c
	}
	return []StatCard{
		card("Errors", "error", "danger", data.ErrorCount),
		card("Warnings", "warning", "warning", data.WarningCount),
		card("Info", "info", "primary", data.InfoCount),
	}
}

func warningCard(label string, count int) StatCard {
	return StatCard{Label: label, Value: strconv.Itoa(count), Tone: "warning"}
}

// detectorCard links a card to the issues from one detector, if there are any.
func detectorCard(data *TemplateData, card StatCard, detector string) StatCard {
	for _, issue := range data.Issues {
		if issue.Type == detector {
			card.Target, card.Detector = anchorIssues, detector
			break
		}
	}
	return card
}

func largestFilesAnchor(data *TemplateData) string {
	return anchorIf(data.Metrics != nil && len(data.Metrics.LargestFiles) > 0, anchorLargestFiles)
}

func complexFunctionsAnchor(data *TemplateData) string {
	return anchorIf(data.Metrics != nil && len(data.Metrics.MostComplexFunctions) > 0, anchorComplexFunctions)
}

func anchorIf(exists bool, anchor string) string {
	if !exists {
		return ""
	}
	return anchor
}
