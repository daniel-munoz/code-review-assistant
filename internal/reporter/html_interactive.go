package reporter

import (
	_ "embed"
	"html/template"
	"sort"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
)

// htmlFiltersJS holds the filter and sort logic. It never touches the page, so
// the tests can run it in Node.
//
//go:embed assets/html_filters.js
var htmlFiltersJS string

// htmlDashboardJS connects that logic to the page.
//
//go:embed assets/html_dashboard.js
var htmlDashboardJS string

// htmlGraphJS draws the dependency graph with vis-network.
//
//go:embed assets/html_graph.js
var htmlGraphJS string

// htmlViewChartsJS switches the charts between languages and projects.
//
//go:embed assets/html_view_charts.js
var htmlViewChartsJS string

//go:embed assets/html_dashboard.css
var htmlDashboardCSS string

// dashboardStyles returns the CSS for what dashboardScript controls.
func dashboardStyles() template.CSS {
	return template.CSS(htmlDashboardCSS)
}

// dashboardScript returns the JavaScript for filtering, sorting and searching.
// It has no dependencies, unlike the charts, so it also works offline.
func dashboardScript() template.JS {
	return template.JS("(function () {\n'use strict';\n" + htmlFiltersJS + htmlDashboardJS + "})();\n")
}

// graphScript returns the JavaScript that draws the dependency graph.
func graphScript() template.JS {
	return template.JS(htmlGraphJS)
}

// viewChartsScript returns the JavaScript that follows the language tabs and the project menu.
func viewChartsScript() template.JS {
	return template.JS(htmlViewChartsJS)
}

// detectorOption is one entry in the detector filter.
type detectorOption struct {
	Type  string
	Label string
	Count int
}

// buildDetectorOptions lists the detectors that found something, by label.
func buildDetectorOptions(issues []*analyzer.Issue) []detectorOption {
	counts := make(map[string]int)
	for _, issue := range issues {
		counts[issue.Type]++
	}

	options := make([]detectorOption, 0, len(counts))
	for issueType, count := range counts {
		options = append(options, detectorOption{Type: issueType, Label: formatIssueTypeForChart(issueType), Count: count})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Label < options[j].Label })
	return options
}
